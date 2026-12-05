package ledger

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"local/ledger/internal/pixiucore"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type fundDirectorySnapshot struct {
	Rows      []pixiucore.PublicFund `json:"rows"`
	UpdatedAt string                 `json:"updated_at"`
	ETag      string                 `json:"etag"`
}
type fundDirectoryCache struct {
	mu      sync.Mutex
	refresh sync.Mutex
	loaded  bool
	data    fundDirectorySnapshot
	err     error
}

func fundDirectoryHash(rows []pixiucore.PublicFund) string {
	data, _ := json.Marshal(rows)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func (s *Server) fundDirectoryPath() string {
	return filepath.Join(filepath.Dir(s.DBPath), "market-data", "fund-directory.json")
}

func (s *Server) readFundDirectory() (fundDirectorySnapshot, error) {
	c := &s.fundDirectory
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loaded {
		return c.data, c.err
	}
	c.loaded = true
	file, e := os.Open(s.fundDirectoryPath())
	if errors.Is(e, os.ErrNotExist) {
		return c.data, nil
	}
	if e != nil {
		c.err = errors.New("公开基金目录缓存无法读取，请更新目录重试")
		return c.data, c.err
	}
	defer file.Close()
	data, e := io.ReadAll(io.LimitReader(file, pixiucore.FundDirectoryMaxBytes+1))
	if e == nil && len(data) <= pixiucore.FundDirectoryMaxBytes {
		e = json.Unmarshal(data, &c.data)
	} else {
		e = errors.New("cache read failed")
	}
	if e == nil {
		e = pixiucore.ValidatePublicFunds(c.data.Rows)
	}
	if e == nil {
		_, e = time.Parse(time.RFC3339Nano, c.data.UpdatedAt)
	}
	if e != nil || c.data.ETag != fundDirectoryHash(c.data.Rows) {
		c.data = fundDirectorySnapshot{}
		c.err = errors.New("公开基金目录缓存无效，请更新目录重试")
	}
	return c.data, c.err
}

func (s *Server) persistFundDirectory(data fundDirectorySnapshot) error {
	path := s.fundDirectoryPath()
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	file, e := os.CreateTemp(filepath.Dir(path), ".fund-directory-*")
	if e != nil {
		return e
	}
	defer os.Remove(file.Name())
	if e = json.NewEncoder(file).Encode(data); e == nil {
		e = file.Sync()
	}
	closeErr := file.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func directorySearchText(text string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		if r >= 0xff01 && r <= 0xff5e {
			return r - 0xfee0
		}
		return r
	}, text))
}

func (s *Server) productFundDirectory(w http.ResponseWriter, r *http.Request, u *identity) {
	if s.productStore(w, r, u, false) == nil {
		return
	}
	q := r.URL.Query()
	limit, offset := 20, 0
	var e error
	if q.Has("limit") {
		limit, e = strconv.Atoi(q.Get("limit"))
		if e != nil {
			limit = 0
		}
	}
	if q.Has("offset") {
		offset, e = strconv.Atoi(q.Get("offset"))
		if e != nil {
			offset = -1
		}
	}
	if limit < 1 || limit > 200 || offset < 0 || offset > 1000000 || len([]rune(q.Get("search"))) > 200 {
		problem(w, 400, "基金目录分页或关键词无效")
		return
	}
	data, e := s.readFundDirectory()
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	if q.Get("etag") != "" && q.Get("etag") != data.ETag {
		depositError(w, pixiucore.ErrConflict)
		return
	}
	search := directorySearchText(q.Get("search"))
	filtered := []pixiucore.PublicFund{}
	types := map[string]int{}
	for _, row := range data.Rows {
		types[row.Type]++
		if (q.Get("type") == "__unclassified" && row.Type != "") || (q.Get("type") != "" && q.Get("type") != "__unclassified" && q.Get("type") != row.Type) {
			continue
		}
		if search != "" && !strings.Contains(directorySearchText(row.Code+" "+row.Name+" "+row.Initials+" "+row.Pinyin), search) {
			continue
		}
		filtered = append(filtered, row)
	}
	rows := []pixiucore.PublicFund{}
	if offset < len(filtered) {
		rows = filtered[offset:min(offset+limit, len(filtered))]
	}
	typeRows := []map[string]any{}
	for name, count := range types {
		typeRows = append(typeRows, map[string]any{"name": name, "count": count})
	}
	sort.Slice(typeRows, func(i, j int) bool { return typeRows[i]["name"].(string) < typeRows[j]["name"].(string) })
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, map[string]any{"rows": rows, "total": len(filtered), "directory_total": len(data.Rows), "limit": limit, "offset": offset, "types": typeRows, "available": len(data.Rows) > 0, "updated_at": data.UpdatedAt, "etag": data.ETag, "source": "东方财富公开基金目录", "source_url": pixiucore.FundDirectoryURL})
}

func (s *Server) productRefreshFundDirectory(w http.ResponseWriter, r *http.Request, u *identity) {
	if s.productStore(w, r, u, true) == nil {
		return
	}
	c := &s.fundDirectory
	c.refresh.Lock()
	defer c.refresh.Unlock()
	source := s.fundDirectorySource
	if source == nil {
		source = pixiucore.EastmoneyFundDirectory{}
	}
	rows, e := source.List(r.Context())
	if e == nil {
		e = pixiucore.ValidatePublicFunds(rows)
	}
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	rows = append([]pixiucore.PublicFund(nil), rows...)
	sort.Slice(rows, func(i, j int) bool { return rows[i].Code < rows[j].Code })
	data := fundDirectorySnapshot{Rows: rows, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano), ETag: fundDirectoryHash(rows)}
	if e = s.persistFundDirectory(data); e != nil {
		problem(w, 500, "公开基金目录保存失败，原目录已保留")
		return
	}
	c.mu.Lock()
	c.data = data
	c.loaded = true
	c.err = nil
	c.mu.Unlock()
	response(w, 200, map[string]any{"records": len(rows), "updated_at": data.UpdatedAt, "etag": data.ETag})
}

func (s *Server) productSelectDirectoryFund(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var body struct {
		Code      string `json:"code"`
		ETag      string `json:"etag"`
		TypeID    int    `json:"type_id"`
		RequestID string `json:"request_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	data, e := s.readFundDirectory()
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	if body.ETag == "" || body.ETag != data.ETag {
		depositError(w, pixiucore.ErrConflict)
		return
	}
	var selected *pixiucore.PublicFund
	for i := range data.Rows {
		if data.Rows[i].Code == body.Code {
			selected = &data.Rows[i]
			break
		}
	}
	if selected == nil {
		problem(w, 400, "基金不在当前公开目录中，请刷新核对")
		return
	}
	out, e := store.SelectDirectoryFund(r.Context(), *selected, body.TypeID, u.ID, body.RequestID)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, out)
}
