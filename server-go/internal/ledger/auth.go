package ledger

import (
	"errors"
	"golang.org/x/crypto/bcrypt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type loginAttempt struct {
	Count int
	Until time.Time
}

var dummyPasswordHash = func() []byte {
	hash, _ := bcrypt.GenerateFromPassword([]byte("richme-nonexistent-account"), bcrypt.DefaultCost)
	return hash
}()

func (s *Server) beginLogin(r *http.Request, username string) (string, int) {
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil {
		host = r.RemoteAddr
	}
	key := digest(host + "\x00" + strings.ToLower(username))
	now := time.Now()
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if s.loginAttempts == nil {
		s.loginAttempts = map[string]loginAttempt{}
	}
	for k, v := range s.loginAttempts {
		if !v.Until.After(now) {
			delete(s.loginAttempts, k)
		}
	}
	a := s.loginAttempts[key]
	if a.Count >= 8 {
		return key, int(time.Until(a.Until).Seconds()) + 1
	}
	if len(s.loginAttempts) >= 10000 {
		return key, 60
	}
	if a.Count == 0 {
		a.Until = now.Add(15 * time.Minute)
	}
	a.Count++
	s.loginAttempts[key] = a
	return key, 0
}
func (s *Server) clearLogin(key string) {
	s.authMu.Lock()
	delete(s.loginAttempts, key)
	s.authMu.Unlock()
}
func rateProblem(w http.ResponseWriter, seconds int) {
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	problem(w, 429, "登录尝试过多，请稍后再试")
}
func (s *Server) validCurrentPassword(r *http.Request, u *identity, password string) bool {
	key, wait := s.beginLogin(r, u.Name)
	if wait > 0 {
		return false
	}
	var hash string
	if s.DB.QueryRow("SELECT password_hash FROM users WHERE id=?", u.ID).Scan(&hash) != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return false
	}
	s.clearLogin(key)
	return true
}
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, u *identity) {
	var body struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !decode(w, r, &body) {
		return
	}
	if !validCredentials(credentials{Username: u.Name, Password: body.New}) {
		problem(w, 400, "新密码须为 10–72 字节")
		return
	}
	if !s.validCurrentPassword(r, u, body.Current) {
		problem(w, 403, "当前密码错误或尝试过多")
		return
	}
	token, e := s.replacePassword(u.ID, body.New, u.ID, true, body.Current)
	if e != nil {
		problem(w, 500, "密码更新失败")
		return
	}
	response(w, 200, map[string]string{"token": token})
}
func (s *Server) replacePassword(target, password, actor string, keepSession bool, currentPassword string) (string, error) {
	hash, e := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if e != nil {
		return "", e
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if keepSession {
		var currentHash string
		if tx.QueryRow("SELECT password_hash FROM users WHERE id=?", target).Scan(&currentHash) != nil || bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(currentPassword)) != nil {
			return "", errors.New("password changed concurrently")
		}
	}
	res, e := tx.Exec("UPDATE users SET password_hash=? WHERE id=?", string(hash), target)
	if e != nil {
		return "", e
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return "", errors.New("user not found")
	}
	if _, e = tx.Exec("DELETE FROM sessions WHERE user_id=?", target); e != nil {
		return "", e
	}
	fresh := ""
	if keepSession {
		fresh = token()
		if _, e = tx.Exec("INSERT INTO sessions VALUES(?,?,?)", digest(fresh), target, time.Now().UTC().Add(7*24*time.Hour).Format(time.RFC3339Nano)); e != nil {
			return "", e
		}
	}
	if _, e = tx.Exec("INSERT INTO user_audit VALUES(?,?,?,?,?)", id(), actor, "password.change", target, now()); e != nil {
		return "", e
	}
	if e = tx.Commit(); e != nil {
		return "", e
	}
	return fresh, nil
}
func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request, u *identity) {
	if !u.Admin {
		problem(w, 403, "需要管理员权限")
		return
	}
	if r.PathValue("user") == u.ID {
		problem(w, 400, "请使用修改本人密码")
		return
	}
	var body struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !decode(w, r, &body) {
		return
	}
	if len(body.New) < 10 || len(body.New) > 72 {
		problem(w, 400, "新密码须为 10–72 字节")
		return
	}
	if !s.validCurrentPassword(r, u, body.Current) {
		problem(w, 403, "管理员密码错误或尝试过多")
		return
	}
	if _, e := s.replacePassword(r.PathValue("user"), body.New, u.ID, false, ""); e != nil {
		problem(w, 400, "用户不存在或无法更新")
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) listUsers(w http.ResponseWriter, r *http.Request, u *identity) {
	if !u.Admin {
		problem(w, 403, "需要管理员权限")
		return
	}
	rows, e := s.DB.Query("SELECT u.id,u.username,u.is_admin,COALESCE(d.disabled,0) FROM users u LEFT JOIN user_state d ON d.user_id=u.id ORDER BY u.username")
	if e != nil {
		problem(w, 500, "用户列表读取失败")
		return
	}
	defer rows.Close()
	data := []map[string]any{}
	for rows.Next() {
		var id, name string
		var admin, disabled int
		if e = rows.Scan(&id, &name, &admin, &disabled); e != nil {
			problem(w, 500, "用户列表读取失败")
			return
		}
		data = append(data, map[string]any{"id": id, "username": name, "admin": admin == 1, "disabled": disabled == 1})
	}
	response(w, 200, data)
}
func (s *Server) setUserState(w http.ResponseWriter, r *http.Request, u *identity) {
	if !u.Admin {
		problem(w, 403, "需要管理员权限")
		return
	}
	target := r.PathValue("user")
	if target == u.ID {
		problem(w, 400, "不能停用自己")
		return
	}
	var body struct {
		Disabled bool `json:"disabled"`
	}
	if !decode(w, r, &body) {
		return
	}
	tx, e := s.DB.Begin()
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	defer tx.Rollback()
	var admin int
	if tx.QueryRow("SELECT is_admin FROM users WHERE id=?", target).Scan(&admin) != nil || admin != 0 {
		problem(w, 400, "用户不存在或为管理员")
		return
	}
	if _, e = tx.Exec("INSERT INTO user_state(user_id,disabled) VALUES(?,?) ON CONFLICT(user_id) DO UPDATE SET disabled=excluded.disabled", target, body.Disabled); e != nil {
		problem(w, 500, "更新失败")
		return
	}
	if body.Disabled {
		if _, e = tx.Exec("DELETE FROM sessions WHERE user_id=?", target); e != nil {
			problem(w, 500, "更新失败")
			return
		}
	}
	if _, e = tx.Exec("INSERT INTO user_audit VALUES(?,?,?,?,?)", id(), u.ID, "user.state", target, now()); e != nil {
		problem(w, 500, "更新失败")
		return
	}
	if e = tx.Commit(); e != nil {
		problem(w, 500, "更新失败")
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
