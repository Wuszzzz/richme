package pixiucore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const SecurityDirectoryMaxBytes = 32 << 20
const SecurityDirectoryURL = "https://vip.stock.finance.sina.com.cn/quotes_service/api/json_v2.php/"

type PublicSecurity struct {
	NameUnavailable bool   `json:"name_unavailable,omitempty"`
	Symbol          string `json:"symbol"`
	Code            string `json:"code"`
	Name            string `json:"name"`
	Pinyin          string `json:"pinyin"`
	Exchange        string `json:"exchange"`
	Market          int    `json:"market"`
	Category        string `json:"category"`
	Currency        string `json:"currency"`
	TypeID          int    `json:"type_id"`
}
type SecurityDirectorySource interface {
	List(context.Context) ([]PublicSecurity, error)
}
type SinaSecurityDirectory struct{ Client *http.Client }
type securityDirectorySegment struct {
	Node, Category string
	Market         int
}

var securityDirectorySegments = []securityDirectorySegment{
	{"hs_a", "stock", 1}, {"hs_b", "stock", 2}, {"etf_hq_fund", "etf", 1}, {"lof_hq_fund", "lof", 1}, {"sh_z", "bond", 1}, {"sz_z", "bond", 1}, {"hskzz_z", "convertible", 1},
}

const securityDirectoryRequestLimit = 80000
const securityDirectoryResponseMaxBytes = 16 << 20

func securityDirectoryType(category string) int {
	switch category {
	case "stock":
		return 1
	case "etf", "lof":
		return 2
	case "bond", "convertible":
		return 3
	}
	return 0
}
func ValidatePublicSecurities(rows []PublicSecurity) error {
	if len(rows) == 0 || len(rows) > 100000 {
		return errors.New("证券目录数量无效")
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if !mainlandSymbol.MatchString(row.Symbol) || row.Code != row.Symbol[2:] || seen[row.Symbol] || row.Exchange != row.Symbol[:2] || row.TypeID != securityDirectoryType(row.Category) || row.TypeID == 0 || row.Market < 1 || row.Market > 3 {
			return errors.New("证券目录含无效或重复的代码与分类")
		}
		seen[row.Symbol] = true
		expected := "CNY"
		if row.Market == 2 {
			expected = "USD"
			if row.Exchange != "sh" {
				return errors.New("沪市B股交易所不符")
			}
		}
		if row.Market == 3 {
			expected = "HKD"
			if row.Exchange != "sz" {
				return errors.New("深市B股交易所不符")
			}
		}
		if row.Currency != expected {
			return errors.New("证券目录币种与市场不符")
		}
		if strings.TrimSpace(row.Name) == "" || !utf8.ValidString(row.Name) || !utf8.ValidString(row.Pinyin) || len([]rune(row.Name)) > 100 || len([]rune(row.Pinyin)) > 1000 || strings.IndexFunc(row.Name+row.Pinyin, unicode.IsControl) >= 0 {
			return errors.New("证券目录名称或拼音无效")
		}
	}
	return nil
}
func parseSinaSecurities(data []byte, segment securityDirectorySegment) ([]PublicSecurity, error) {
	var raw []struct {
		Symbol string `json:"symbol"`
		Code   string `json:"code"`
		Name   string `json:"name"`
	}
	if len(data) > securityDirectoryResponseMaxBytes || json.Unmarshal(data, &raw) != nil || raw == nil {
		return nil, errors.New("证券目录分页格式已变化")
	}
	rows := make([]PublicSecurity, 0, len(raw))
	for _, entry := range raw {
		symbol := strings.ToLower(strings.TrimSpace(entry.Symbol))
		if !mainlandSymbol.MatchString(symbol) || entry.Code != "" && entry.Code != symbol[2:] {
			return nil, errors.New("证券目录分页包含不一致的代码")
		}
		market, currency := segment.Market, "CNY"
		if market == 2 {
			if strings.HasPrefix(symbol, "sh") {
				currency = "USD"
			} else if strings.HasPrefix(symbol, "sz") {
				market, currency = 3, "HKD"
			} else {
				return nil, errors.New("B股交易所无法识别")
			}
		}
		name := strings.TrimSpace(entry.Name)
		missing := name == ""
		if missing {
			name = "名称暂缺"
		}
		rows = append(rows, PublicSecurity{NameUnavailable: missing, Symbol: symbol, Code: symbol[2:], Name: name, Pinyin: personPinyin(name), Exchange: symbol[:2], Market: market, Category: segment.Category, Currency: currency, TypeID: securityDirectoryType(segment.Category)})
	}
	if len(rows) > 0 {
		if err := ValidatePublicSecurities(rows); err != nil {
			return nil, err
		}
	}
	return rows, nil
}
func (s SinaSecurityDirectory) fetch(ctx context.Context, method string, q url.Values) ([]byte, error) {
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || r.URL.Host != "vip.stock.finance.sina.com.cn" || len(via) > 2 {
				return errors.New("unexpected security-directory redirect")
			}
			return nil
		}}
	}
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(time.Duration(attempt) * 250 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, SecurityDirectoryURL+method+"?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 RICHME")
		req.Header.Set("Referer", "https://finance.sina.com.cn/")
		response, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(response.Body, securityDirectoryResponseMaxBytes+1))
		response.Body.Close()
		if response.StatusCode == 200 && readErr == nil && len(data) <= securityDirectoryResponseMaxBytes {
			return data, nil
		}
	}
	return nil, errors.New("公开证券目录暂时无法读取，请稍后重试")
}

// Sina's count endpoint can both overcount and undercount. The simple endpoint
// returns the whole node (without the 100-row quote-page cap). Read both sort
// directions and require identical identities plus an empty next page. Never
// evaluate provider JavaScript or accept an incomplete/truncated node.
func (s SinaSecurityDirectory) segment(ctx context.Context, seg securityDirectorySegment) ([]PublicSecurity, error) {
	read := func(ascending, page string) ([]PublicSecurity, error) {
		b, err := s.fetch(ctx, "Market_Center.getHQNodeDataSimple", url.Values{"node": {seg.Node}, "page": {page}, "num": {"80000"}, "sort": {"symbol"}, "asc": {ascending}})
		if err != nil {
			return nil, err
		}
		return parseSinaSecurities(b, seg)
	}
	rows, err := read("1", "1")
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || len(rows) >= securityDirectoryRequestLimit {
		return nil, errors.New("证券目录为空或超过读取范围")
	}
	mirror, err := read("0", "1")
	if err != nil {
		return nil, err
	}
	if len(rows) != len(mirror) {
		return nil, errors.New("证券目录两次读取数量不一致，请重试")
	}
	seen := make(map[string]PublicSecurity, len(rows))
	for _, row := range rows {
		seen[row.Symbol] = row
	}
	for _, row := range mirror {
		if prior, ok := seen[row.Symbol]; !ok || prior != row {
			return nil, errors.New("证券目录内容变化或被截断，请重新更新")
		}
	}
	tail, err := read("1", "2")
	if err != nil {
		return nil, err
	}
	if len(tail) != 0 {
		return nil, errors.New("证券目录仍有未读取的分页，请稍后重试")
	}
	return rows, nil
}
func (s SinaSecurityDirectory) List(ctx context.Context) ([]PublicSecurity, error) {
	ctx, cancel := context.WithTimeout(ctx, 100*time.Second)
	defer cancel()
	work := make(chan securityDirectorySegment)
	all := map[string][]PublicSecurity{}
	var mu sync.Mutex
	var failure error
	var group sync.WaitGroup
	for i := 0; i < 3; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for seg := range work {
				rows, err := s.segment(ctx, seg)
				mu.Lock()
				if err != nil && failure == nil {
					failure = fmt.Errorf("%s (%s)：%w", seg.Category, seg.Node, err)
					cancel()
				}
				if err == nil {
					all[seg.Node] = rows
				}
				mu.Unlock()
			}
		}()
	}
send:
	for _, seg := range securityDirectorySegments {
		select {
		case work <- seg:
		case <-ctx.Done():
			break send
		}
	}
	close(work)
	group.Wait()
	if failure != nil {
		return nil, failure
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	merged := map[string]PublicSecurity{}
	for _, seg := range securityDirectorySegments {
		for _, row := range all[seg.Node] {
			if prior, ok := merged[row.Symbol]; ok {
				if seg.Category != "convertible" || prior.TypeID != 3 || prior.Code != row.Code {
					return nil, errors.New("证券目录存在冲突分类")
				}
			}
			merged[row.Symbol] = row
		}
	}
	rows := make([]PublicSecurity, 0, len(merged))
	for _, row := range merged {
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Symbol < rows[j].Symbol })
	return rows, ValidatePublicSecurities(rows)
}

type SecurityDirectorySelection struct {
	ID            string `json:"id"`
	Created       bool   `json:"created"`
	Replayed      bool   `json:"replayed"`
	ExistingType  int64  `json:"existing_type"`
	DirectoryType int    `json:"directory_type"`
}

// Add only the selected instrument. Existing user classifications and metadata win.
func (s *Store) SelectDirectorySecurity(ctx context.Context, row PublicSecurity, legacyCodeUnique bool, actor, request string) (SecurityDirectorySelection, error) {
	out := SecurityDirectorySelection{}
	if err := ValidatePublicSecurities([]PublicSecurity{row}); err != nil {
		return out, err
	}
	if row.NameUnavailable {
		return out, errors.New("来源未提供证券名称，请手动补充名称后添加")
	}
	if strings.TrimSpace(request) == "" || len(request) > 128 {
		return out, errors.New("请确认本次证券选择")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	old, hash, replayed, err := mutationReplay(tx, actor, request, []any{"security-directory.select", row})
	if err != nil {
		return out, err
	}
	if replayed {
		var typ int64
		var code string
		if err = tx.QueryRow("SELECT BondTypeID,BondCode FROM Bond WHERE BondID=? AND isDeleted=0", old).Scan(&typ, &code); err != nil {
			return out, ErrConflict
		}
		code = strings.ToLower(strings.TrimSpace(code))
		if code != row.Symbol && (code != row.Code || !legacyCodeUnique || typ == 9) {
			return out, ErrConflict
		}
		return SecurityDirectorySelection{ID: old, Replayed: true, ExistingType: typ, DirectoryType: row.TypeID}, nil
	}
	rows, err := queryTx(tx, "SELECT BondID,BondTypeID,BondCode FROM Bond WHERE lower(trim(BondCode)) IN(?,?) AND isDeleted=0 ORDER BY BondID LIMIT 2", row.Code, row.Symbol)
	if err != nil {
		return out, err
	}
	if len(rows) > 1 {
		return out, errors.New("账本已有多条相同代码的证券，请返回列表核对")
	}
	if len(rows) == 1 {
		if strings.ToLower(stringsTrim(rows[0]["BondCode"])) == row.Code && (!legacyCodeUnique || parseInt(rows[0]["BondTypeID"]) == 9) {
			return out, errors.New("账本已有同码证券但交易所不明确，请先在证券管理中补充 sh、sz 或 bj 前缀")
		}
		out.ID = stringsTrim(rows[0]["BondID"])
		out.ExistingType = parseInt(rows[0]["BondTypeID"])
	} else {
		out.ID, err = saveCatalogTx(tx, "Bond", "", map[string]any{"BondCode": row.Symbol, "BondName": row.Name, "BondNamePY": row.Pinyin, "BondTypeID": row.TypeID}, actor, 0)
		if err != nil {
			return out, err
		}
		out.Created = true
	}
	out.DirectoryType = row.TypeID
	if err = mutationReceipt(tx, actor, request, hash, out.ID); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
