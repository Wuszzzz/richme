package pixiucore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const FundDirectoryURL = "https://fund.eastmoney.com/js/fundcode_search.js"
const FundDirectoryMaxBytes = 16 * 1024 * 1024

type PublicFund struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Initials string `json:"initials"`
	Pinyin   string `json:"pinyin"`
	Type     string `json:"type"`
	TypeID   int    `json:"type_id"`
}

type FundDirectorySource interface {
	List(context.Context) ([]PublicFund, error)
}
type EastmoneyFundDirectory struct{ Client *http.Client }

var fundDirectoryDeclaration = regexp.MustCompile(`^var\s+r\s*=\s*`)

func ValidatePublicFunds(rows []PublicFund) error {
	if len(rows) == 0 || len(rows) > 100000 {
		return errors.New("公开基金目录数量无效")
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if !fundCodePattern.MatchString(row.Code) || seen[row.Code] || row.Name == "" || row.TypeID != 1 && row.TypeID != 2 {
			return errors.New("公开基金目录包含无效或重复资料")
		}
		seen[row.Code] = true
		for _, field := range []struct {
			value string
			max   int
		}{{row.Name, 100}, {row.Initials, 200}, {row.Pinyin, 500}, {row.Type, 100}} {
			if !utf8.ValidString(field.value) || len([]rune(field.value)) > field.max || strings.IndexFunc(field.value, unicode.IsControl) >= 0 {
				return errors.New("公开基金目录字段无效")
			}
		}
	}
	return nil
}

func ParseFundDirectory(data []byte) ([]PublicFund, error) {
	if len(data) > FundDirectoryMaxBytes {
		return nil, errors.New("公开基金目录响应过大")
	}
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	declaration := fundDirectoryDeclaration.FindIndex(data)
	if declaration == nil {
		return nil, errors.New("公开基金目录格式已变化")
	}
	data = bytes.TrimSpace(data[declaration[1]:])
	data = bytes.TrimSpace(bytes.TrimSuffix(data, []byte(";")))
	var raw [][]string
	if e := json.Unmarshal(data, &raw); e != nil {
		return nil, errors.New("公开基金目录未返回可识别的数据")
	}
	rows := make([]PublicFund, 0, len(raw))
	for _, r := range raw {
		if len(r) != 5 {
			return nil, errors.New("公开基金目录字段已变化")
		}
		row := PublicFund{Code: strings.TrimSpace(r[0]), Initials: strings.TrimSpace(r[1]), Name: strings.TrimSpace(r[2]), Type: strings.TrimSpace(r[3]), Pinyin: strings.TrimSpace(r[4]), TypeID: 2}
		if strings.HasPrefix(row.Type, "货币") {
			row.TypeID = 1
		}
		rows = append(rows, row)
	}
	if e := ValidatePublicFunds(rows); e != nil {
		return nil, e
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Code < rows[j].Code })
	return rows, nil
}

func (source EastmoneyFundDirectory) List(ctx context.Context) ([]PublicFund, error) {
	client := source.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || req.URL.Host != "fund.eastmoney.com" || len(via) > 2 {
				return errors.New("unexpected fund-directory redirect")
			}
			return nil
		}}
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, FundDirectoryURL, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "RICHME")
	req.Header.Set("Referer", "https://fund.eastmoney.com/")
	res, e := client.Do(req)
	if e != nil {
		return nil, errors.New("公开基金目录暂时无法连接")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("公开基金目录返回状态 %d", res.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, FundDirectoryMaxBytes+1))
	if e != nil {
		return nil, errors.New("公开基金目录读取失败")
	}
	return ParseFundDirectory(data)
}

type FundDirectorySelection struct {
	ID       string `json:"id"`
	Created  bool   `json:"created"`
	Replayed bool   `json:"replayed"`
}

// Select one confirmed listing. Existing user metadata always takes precedence.
func (s *Store) SelectDirectoryFund(ctx context.Context, fund PublicFund, typ int, actor, request string) (FundDirectorySelection, error) {
	out := FundDirectorySelection{}
	if e := ValidatePublicFunds([]PublicFund{fund}); e != nil {
		return out, e
	}
	if typ != 1 && typ != 2 || request == "" {
		return out, errors.New("请确认基金类型和本次选择")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	old, hash, replayed, e := mutationReplay(tx, actor, request, []any{"fund-directory.select", fund, typ})
	if e != nil {
		return out, e
	}
	if replayed {
		var count int
		if e = tx.QueryRow("SELECT COUNT(*) FROM Fund WHERE FundID=? AND FundCode=? AND isDeleted=0", old, fund.Code).Scan(&count); e != nil {
			return out, e
		}
		if count != 1 {
			return out, ErrConflict
		}
		return FundDirectorySelection{ID: old, Replayed: true}, nil
	}
	existing, e := queryTx(tx, "SELECT FundID FROM Fund WHERE FundCode=? AND isDeleted=0 ORDER BY FundID LIMIT 2", fund.Code)
	if e != nil {
		return out, e
	}
	if len(existing) > 1 {
		return out, errors.New("账本已有多条相同基金代码，请从本账本基金列表核对选择")
	}
	if len(existing) == 1 {
		out.ID = stringsTrim(existing[0]["FundID"])
	} else {
		out.ID, e = saveCatalogTx(tx, "Fund", "", map[string]any{"FundCode": fund.Code, "FundName": fund.Name, "FundNamePY": strings.TrimSpace(fund.Pinyin + " " + fund.Initials), "FundTypeID": typ}, actor, 0)
		if e != nil {
			return out, e
		}
		out.Created = true
	}
	if e = mutationReceipt(tx, actor, request, hash, out.ID); e != nil {
		return out, e
	}
	return out, tx.Commit()
}
