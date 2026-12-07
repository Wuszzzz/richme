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
)

type securityDirectorySnapshot struct {
	Rows      []pixiucore.PublicSecurity `json:"rows"`
	UpdatedAt string                     `json:"updated_at"`
	ETag      string                     `json:"etag"`
}
type securityDirectoryCache struct {
	mu      sync.Mutex
	refresh sync.Mutex
	loaded  bool
	data    securityDirectorySnapshot
	err     error
}

func securityDirectoryHash(rows []pixiucore.PublicSecurity) string {
	b, _ := json.Marshal(rows)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (s *Server) securityDirectoryPath() string {
	return filepath.Join(filepath.Dir(s.DBPath), "market-data", "security-directory.json")
}
func (s *Server) readSecurityDirectory() (securityDirectorySnapshot, error) {
	c := &s.securityDirectory
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loaded {
		return c.data, c.err
	}
	c.loaded = true
	file, err := os.Open(s.securityDirectoryPath())
	if errors.Is(err, os.ErrNotExist) {
		return c.data, nil
	}
	if err != nil {
		c.err = errors.New("证券目录缓存无法读取，请更新重试")
		return c.data, c.err
	}
	defer file.Close()
	b, err := io.ReadAll(io.LimitReader(file, pixiucore.SecurityDirectoryMaxBytes+1))
	if err == nil && len(b) <= pixiucore.SecurityDirectoryMaxBytes {
		err = json.Unmarshal(b, &c.data)
	} else {
		err = errors.New("cache too large")
	}
	if err == nil {
		err = pixiucore.ValidatePublicSecurities(c.data.Rows)
	}
	if err == nil {
		_, err = time.Parse(time.RFC3339Nano, c.data.UpdatedAt)
	}
	if err != nil || c.data.ETag != securityDirectoryHash(c.data.Rows) {
		c.data = securityDirectorySnapshot{}
		c.err = errors.New("证券目录缓存无效，请更新重试")
	}
	return c.data, c.err
}
func (s *Server) ensureSecurityDirectory(r *http.Request, force bool) (securityDirectorySnapshot, error) {
	c := &s.securityDirectory
	prior, err := s.readSecurityDirectory()
	if !force && err == nil && len(prior.Rows) > 0 {
		return prior, nil
	}
	c.refresh.Lock()
	defer c.refresh.Unlock()
	current, currentErr := s.readSecurityDirectory()
	if !force && currentErr == nil && len(current.Rows) > 0 {
		return current, nil
	}
	if force && currentErr == nil && current.UpdatedAt != prior.UpdatedAt {
		return current, nil
	}
	if force && currentErr == nil && len(current.Rows) > 0 {
		if at, e := time.Parse(time.RFC3339Nano, current.UpdatedAt); e == nil && time.Since(at) < time.Minute {
			return current, nil
		}
	}
	source := s.securityDirectorySource
	if source == nil {
		source = pixiucore.SinaSecurityDirectory{}
	}
	rows, err := source.List(r.Context())
	if err != nil {
		return current, err
	}
	if err = pixiucore.ValidatePublicSecurities(rows); err != nil {
		return current, err
	}
	rows = append([]pixiucore.PublicSecurity(nil), rows...)
	sort.Slice(rows, func(i, j int) bool { return rows[i].Symbol < rows[j].Symbol })
	data := securityDirectorySnapshot{Rows: rows, UpdatedAt: now(), ETag: securityDirectoryHash(rows)}
	path := s.securityDirectoryPath()
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return current, errors.New("证券目录无法保存，原目录保留")
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".security-directory-*")
	if err != nil {
		return current, errors.New("证券目录无法保存，原目录保留")
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(data)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return current, errors.New("证券目录无法保存，原目录保留")
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return current, errors.New("证券目录无法保存，原目录保留")
	}
	c.mu.Lock()
	c.loaded, c.data, c.err = true, data, nil
	c.mu.Unlock()
	return data, nil
}
func (s *Server) productSecurityDirectory(w http.ResponseWriter, r *http.Request, u *identity) {
	if s.productStore(w, r, u, false) == nil {
		return
	}
	q := r.URL.Query()
	number := func(raw string, fallback int) (int, error) {
		if raw == "" {
			return fallback, nil
		}
		return strconv.Atoi(raw)
	}
	limit, limitErr := number(q.Get("limit"), 20)
	offset, offsetErr := number(q.Get("offset"), 0)
	market, marketErr := number(q.Get("market"), 0)
	if limitErr != nil || offsetErr != nil || marketErr != nil {
		problem(w, 400, "证券目录筛选或分页无效")
		return
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 100000 || market < 0 || market > 3 || len([]rune(q.Get("search"))) > 200 || q.Get("exchange") != "" && !strings.Contains(" sh sz bj ", " "+q.Get("exchange")+" ") || q.Get("category") != "" && !strings.Contains(" stock etf lof bond convertible ", " "+q.Get("category")+" ") {
		problem(w, 400, "证券目录筛选或分页无效")
		return
	}
	// A first read fills only the public cache; no book records are created.
	data, err := s.ensureSecurityDirectory(r, false)
	if err != nil {
		problem(w, 502, err.Error())
		return
	}
	if stamp := q.Get("etag"); stamp != "" && stamp != data.ETag {
		depositError(w, pixiucore.ErrConflict)
		return
	}
	search := directorySearchText(q.Get("search"))
	filtered := []pixiucore.PublicSecurity{}
	categories := map[string]int{}
	for _, row := range data.Rows {
		if market != 0 && row.Market != market || q.Get("exchange") != "" && q.Get("exchange") != row.Exchange {
			continue
		}
		categories[row.Category]++
		if q.Get("category") != "" && row.Category != q.Get("category") {
			continue
		}
		if search != "" && !strings.Contains(directorySearchText(row.Code+" "+row.Symbol+" "+row.Name+" "+row.Pinyin), search) {
			continue
		}
		filtered = append(filtered, row)
	}
	rows := []pixiucore.PublicSecurity{}
	if offset < len(filtered) {
		rows = filtered[offset:min(offset+limit, len(filtered))]
	}
	codeCounts := map[string]int{}
	for _, row := range data.Rows {
		codeCounts[row.Code]++
	}
	type directoryListing struct {
		pixiucore.PublicSecurity
		LegacyCodeUnique bool `json:"legacy_code_unique"`
	}
	listings := make([]directoryListing, 0, len(rows))
	for _, row := range rows {
		listings = append(listings, directoryListing{row, codeCounts[row.Code] == 1})
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, map[string]any{"rows": listings, "total": len(filtered), "directory_total": len(data.Rows), "limit": limit, "offset": offset, "categories": categories, "updated_at": data.UpdatedAt, "etag": data.ETag, "source": "新浪财经公开证券目录", "coverage": "沪深北股票、B股、ETF、LOF、债券和可转债", "available": true})
}
func (s *Server) productRefreshSecurityDirectory(w http.ResponseWriter, r *http.Request, u *identity) {
	if s.productStore(w, r, u, true) == nil {
		return
	}
	data, err := s.ensureSecurityDirectory(r, true)
	if err != nil {
		problem(w, 502, err.Error())
		return
	}
	response(w, 200, map[string]any{"records": len(data.Rows), "updated_at": data.UpdatedAt, "etag": data.ETag})
}
func (s *Server) productSelectDirectorySecurity(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var body struct {
		Symbol    string `json:"symbol"`
		ETag      string `json:"etag"`
		RequestID string `json:"request_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	data, err := s.readSecurityDirectory()
	if err != nil {
		problem(w, 400, err.Error())
		return
	}
	if body.ETag == "" || body.ETag != data.ETag {
		depositError(w, pixiucore.ErrConflict)
		return
	}
	var row *pixiucore.PublicSecurity
	for i := range data.Rows {
		if data.Rows[i].Symbol == body.Symbol {
			row = &data.Rows[i]
			break
		}
	}
	if row == nil {
		problem(w, 400, "证券不在当前市场目录中，请重新查询")
		return
	}
	codeCount := 0
	for _, item := range data.Rows {
		if item.Code == row.Code {
			codeCount++
		}
	}
	result, err := store.SelectDirectorySecurity(r.Context(), *row, codeCount == 1, u.ID, body.RequestID)
	if err != nil {
		depositError(w, err)
		return
	}
	response(w, 200, result)
}
