package ledger

import (
	"context"
	"errors"
	"local/ledger/internal/pixiucore"
	"local/ledger/internal/xiaobei"
	"net/http"
	"time"
)

func (s *Server) nativeXiaoBei(w http.ResponseWriter, r *http.Request, u *identity) {
	if _, mcp := r.Context().Value(mcpIdentityKey{}).(*identity); mcp {
		problem(w, 403, "小倍连接请在网页中管理")
		return
	}
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	account := r.PathValue("key")
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	book := r.PathValue("book")
	if r.PathValue("action") == "connection" {
		c, _, err := s.loadXiaobeiConnection(ctx, u.ID, book, account)
		if err != nil && c.State == "" {
			problem(w, 500, "无法读取小倍连接，请稍后重试")
			return
		}
		if err != nil && c.ID == "" {
			c.State = "disconnected"
		}
		response(w, 200, map[string]any{"connection": c})
		return
	}
	if r.PathValue("action") == "disconnect" {
		var body struct {
			ID       string `json:"connection_id"`
			Revision int64  `json:"connection_revision"`
		}
		if !decode(w, r, &body) {
			return
		}
		if err := s.disconnectXiaobei(ctx, u.ID, book, account, body.ID, body.Revision); err != nil {
			depositError(w, err)
			return
		}
		response(w, 200, map[string]any{"connection": xiaobeiConnection{State: "disconnected"}})
		return
	}
	if action := r.PathValue("action"); action == "preview" || action == "import" {
		var body struct {
			pixiucore.XiaoBeiImportRequest
			ConnectionID string `json:"connection_id,omitempty"`
		}
		if !decodeLimit(w, r, &body, 5<<20) {
			return
		}
		body.Account, body.Actor = account, u.ID
		value, e := store.ImportXiaoBei(ctx, body.XiaoBeiImportRequest, action == "preview")
		if e != nil {
			depositError(w, e)
			return
		}
		connectionWarning := ""
		if action == "import" && value.Applied && body.ConnectionID != "" {
			_, err := s.DB.ExecContext(ctx, `UPDATE xiaobei_connections SET updated_at=?,last_request_id=? WHERE id=? AND user_id=? AND book_id=? AND account_id=? AND source_id=? AND last_request_id<>?`, now(), body.RequestID, body.ConnectionID, u.ID, book, account, body.SourceAccount, body.RequestID)
			if err != nil {
				connectionWarning = "持仓已更新，连接记录暂未保存；请重新读取核对"
			}
		}
		response(w, 200, struct {
			pixiucore.XiaoBeiImportResult
			ConnectionWarning string `json:"connection_warning,omitempty"`
		}{value, connectionWarning})
		return
	}
	workspace, e := store.FundWorkspace(r.Context(), account)
	if e != nil {
		depositError(w, e)
		return
	}
	if workspace["currency"] != "CNY" {
		problem(w, 400, "小贝持仓以人民币计价，请选择CNY基金账户")
		return
	}
	var closed int
	if e = store.DB.QueryRowContext(ctx, "SELECT isWriteoff FROM Account WHERE AccountID=? AND isDeleted=0", account).Scan(&closed); e != nil || closed != 0 {
		problem(w, 400, "该基金账户不可用于导入，请先恢复账户")
		return
	}
	source := s.xiaobeiSource
	if source == nil {
		source = xiaobei.New()
	}
	switch r.PathValue("action") {
	case "bind":
		var body struct {
			ID         string `json:"connection_id"`
			Revision   int64  `json:"connection_revision"`
			SourceID   string `json:"source_account_id"`
			SourceName string `json:"source_account_name"`
		}
		if !decode(w, r, &body) {
			return
		}
		value, err := s.bindXiaobeiConnection(ctx, u.ID, book, account, body.ID, body.Revision, body.SourceID, body.SourceName)
		if err != nil {
			depositError(w, err)
			return
		}
		response(w, 200, map[string]any{"connection": value})
	case "send-sms":
		var body struct {
			Phone string `json:"phone"`
		}
		if !decode(w, r, &body) {
			return
		}
		if !xiaobei.ValidPhone(body.Phone) {
			problem(w, 400, "请输入有效的中国大陆手机号")
			return
		}
		s.xiaobeiMu.Lock()
		if s.xiaobeiSMS == nil {
			s.xiaobeiSMS = map[string]time.Time{}
		}
		now := time.Now()
		for key, at := range s.xiaobeiSMS {
			if now.Sub(at) > time.Hour {
				delete(s.xiaobeiSMS, key)
			}
		}
		previous := s.xiaobeiSMS[u.ID]
		if now.Sub(previous) < 60*time.Second {
			s.xiaobeiMu.Unlock()
			problem(w, 429, "验证码已发送，请60秒后重试")
			return
		}
		s.xiaobeiSMS[u.ID] = now
		s.xiaobeiMu.Unlock()
		if e = source.SendSMS(ctx, body.Phone); e != nil {
			problem(w, 400, e.Error())
			return
		}
		response(w, 200, map[string]any{"sent": true})
	case "login":
		var body struct {
			Phone              string `json:"phone"`
			Code               string `json:"code"`
			Remember           bool   `json:"remember"`
			ConnectionID       string `json:"connection_id"`
			ConnectionRevision int64  `json:"connection_revision"`
		}
		if !decode(w, r, &body) {
			return
		}
		if !xiaobei.ValidPhone(body.Phone) {
			problem(w, 400, "请输入有效的中国大陆手机号")
			return
		}
		value, e := source.Login(ctx, body.Phone, body.Code)
		if e != nil {
			problem(w, 400, e.Error())
			return
		}
		if body.Remember {
			connection, err := s.saveXiaobeiConnection(ctx, u.ID, book, account, body.Phone, value, body.ConnectionID, body.ConnectionRevision)
			if err != nil {
				if errors.Is(err, pixiucore.ErrConflict) {
					depositError(w, err)
				} else {
					problem(w, 500, "无法保存小倍连接，请检查数据目录权限后重试")
				}
				return
			}
			response(w, 200, map[string]any{"connection": connection})
		} else {
			response(w, 200, value)
		}
	case "snapshot":
		var body struct {
			xiaobei.Credentials
			ConnectionID       string `json:"connection_id"`
			ConnectionRevision int64  `json:"connection_revision"`
		}
		if !decode(w, r, &body) {
			return
		}
		credentials := body.Credentials
		var connection xiaobeiConnection
		if body.ConnectionID != "" {
			connection, credentials, e = s.loadXiaobeiConnection(ctx, u.ID, book, account)
			if e != nil {
				response(w, 400, map[string]any{"error": "小倍登录已失效或保存的授权不可用，请重新登录", "error_code": "xiaobei_login_expired", "connection": connection})
				return
			}
			if connection.ID != body.ConnectionID || connection.Revision != body.ConnectionRevision {
				depositError(w, pixiucore.ErrConflict)
				return
			}
		}
		value, e := source.Snapshot(ctx, credentials)
		if e != nil {
			if connection.ID != "" && errors.Is(e, xiaobei.ErrLoginExpired) {
				s.DB.ExecContext(ctx, `UPDATE xiaobei_connections SET state='expired' WHERE id=? AND revision=?`, connection.ID, connection.Revision)
				connection.Connected, connection.State = false, "expired"
				response(w, 400, map[string]any{"error": "小倍登录已失效，请重新登录", "error_code": "xiaobei_login_expired", "connection": connection})
				return
			}
			problem(w, 400, e.Error())
			return
		}
		if connection.ID != "" {
			connection.CheckedAt = now()
			result, err := s.DB.ExecContext(ctx, `UPDATE xiaobei_connections SET checked_at=? WHERE id=? AND revision=?`, connection.CheckedAt, connection.ID, connection.Revision)
			if err != nil {
				problem(w, 500, "小倍持仓已读取，连接状态暂未保存，请重试")
				return
			}
			if n, _ := result.RowsAffected(); n != 1 {
				depositError(w, pixiucore.ErrConflict)
				return
			}
		}
		response(w, 200, struct {
			xiaobei.Snapshot
			Connection *xiaobeiConnection `json:"connection,omitempty"`
		}{value, func() *xiaobeiConnection {
			if connection.ID == "" {
				return nil
			}
			return &connection
		}()})
	default:
		problem(w, 404, "没有这个小贝导入步骤")
	}
}
