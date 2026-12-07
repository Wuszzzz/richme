package pixiucore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"
)

type XiaoBeiImportRow struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Quantity  string `json:"quantity"`
	Cost      string `json:"cost"`
	Estimated bool   `json:"estimated"`
	NAV       string `json:"nav,omitempty"`
	NAVDate   string `json:"nav_date,omitempty"`
}
type XiaoBeiImportRequest struct {
	Account              string             `json:"-"`
	Actor                string             `json:"-"`
	SourceAccount        string             `json:"source_account_id"`
	SourceName           string             `json:"source_account_name"`
	Date                 string             `json:"date"`
	ExistingMode         string             `json:"existing_mode"`
	AcknowledgeEstimated bool               `json:"acknowledge_estimated"`
	ImportPrices         bool               `json:"import_prices"`
	Rows                 []XiaoBeiImportRow `json:"rows"`
	PreviewETag          string             `json:"preview_etag,omitempty"`
	RequestID            string             `json:"request_id,omitempty"`
}
type XiaoBeiImportChange struct {
	XiaoBeiImportRow
	FundID           string `json:"fund_id"`
	PreviousQuantity string `json:"previous_quantity"`
	PreviousCost     string `json:"previous_cost"`
	Action           string `json:"action"`
	PriceAction      string `json:"price_action,omitempty"`
	Error            string `json:"error,omitempty"`
	TransactionID    string `json:"transaction_id,omitempty"`
}
type XiaoBeiImportResult struct {
	ETag           string                `json:"etag"`
	Valid          bool                  `json:"valid"`
	Applied        bool                  `json:"applied"`
	Replayed       bool                  `json:"replayed,omitempty"`
	Imported       int                   `json:"imported"`
	Skipped        int                   `json:"skipped"`
	CreatedFunds   int                   `json:"created_funds"`
	InsertedPrices int                   `json:"inserted_prices"`
	Rows           []XiaoBeiImportChange `json:"rows"`
}

// ImportXiaoBei simulates or commits one atomic set of holding adjustments.
// A holding snapshot never becomes an invented historical purchase or cash flow.
func (s *Store) ImportXiaoBei(ctx context.Context, r XiaoBeiImportRequest, preview bool) (XiaoBeiImportResult, error) {
	out := XiaoBeiImportResult{Valid: true, Rows: []XiaoBeiImportChange{}}
	if len(r.Rows) == 0 || len(r.Rows) > 1000 {
		return out, errors.New("请选择1至1000条小贝持仓")
	}
	if r.SourceAccount == "" || len(r.SourceAccount) > 128 || len(r.SourceName) > 500 {
		return out, errors.New("请选择小贝来源账户")
	}
	today := time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
	if !ValidDate(r.Date) || r.Date > today {
		return out, errors.New("请选择有效且不晚于今天的持仓截至日期")
	}
	if r.ExistingMode != "skip" && r.ExistingMode != "adjust" {
		return out, errors.New("请选择已有持仓的处理方式")
	}
	if !preview && (r.RequestID == "" || len(r.RequestID) > 100 || r.PreviewETag == "") {
		return out, errors.New("请先核对持仓再确认导入")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return out, e
	}
	requestID := r.RequestID
	if preview {
		requestID = ""
	}
	old, hash, replayed, e := mutationReplay(tx, r.Actor, requestID, []any{"xiaobei.holdings.import", r.Account, r})
	if e != nil {
		return out, e
	}
	if replayed {
		e = json.Unmarshal([]byte(old), &out)
		out.Replayed = true
		return out, e
	}
	kind, currency, e := account(tx, r.Account)
	if e != nil || kind != 10 {
		return out, errors.New("请选择已配置的基金账户")
	}
	if currency != "CNY" {
		return out, errors.New("小贝持仓以人民币计价，请选择CNY基金账户")
	}
	var closed int
	if e = tx.QueryRow("SELECT isWriteoff FROM Account WHERE AccountID=?", r.Account).Scan(&closed); e != nil {
		return out, e
	}
	if closed != 0 {
		return out, errors.New("该基金账户已停用，请先恢复")
	}
	var seq int64
	if e = tx.QueryRow("SELECT COALESCE(MAX(seq),0) FROM _ledger_changes").Scan(&seq); e != nil {
		return out, e
	}
	stampRequest := r
	stampRequest.PreviewETag, stampRequest.RequestID = "", ""
	body, _ := json.Marshal([]any{seq, r.Account, r.Actor, stampRequest})
	digest := sha256.Sum256(body)
	out.ETag = hex.EncodeToString(digest[:])
	if !preview && r.PreviewETag != out.ETag {
		return out, ErrConflict
	}
	events, e := fundEvents(tx)
	if e != nil {
		return out, e
	}
	seen := map[string]bool{}
	for _, row := range r.Rows {
		change := XiaoBeiImportChange{XiaoBeiImportRow: row, Action: "adjust", PreviousQuantity: "0", PreviousCost: "0.00"}
		fail := func(message string) { change.Error = message; out.Valid = false; out.Rows = append(out.Rows, change) }
		if !fundCodePattern.MatchString(row.Code) || row.Name == "" || len(row.Name) > 500 {
			fail("请核对六位基金代码和基金名称")
			continue
		}
		if seen[row.Code] {
			fail("来源账户内同一基金出现多条，请只选择一条或核对来源账户")
			continue
		}
		seen[row.Code] = true
		quantity, err := decimal(row.Quantity, false)
		if err != nil || quantity.Sign() <= 0 {
			fail("持仓份额须为正数，最多8位小数")
			continue
		}
		if row.Cost == "" {
			fail("请确认持仓总成本")
			continue
		}
		cost, err := money(row.Cost, true)
		if err != nil {
			fail("持仓总成本须精确到分")
			continue
		}
		funds, err := queryTx(tx, "SELECT FundID FROM Fund WHERE FundCode=? AND isDeleted=0 AND FundTypeID<>0", row.Code)
		if err != nil {
			return out, err
		}
		if len(funds) > 1 {
			fail("账本存在多条相同代码的基金资料，请先合并核对")
			continue
		}
		if len(funds) == 1 {
			change.FundID = fmt.Sprint(funds[0]["FundID"])
		}
		position := positionFor(tx, fundPosition{}, r.Account)
		future := false
		for _, event := range events {
			if event.Account != r.Account || event.Fund != change.FundID {
				continue
			}
			if event.Date > r.Date {
				future = true
				break
			}
			position, err = applyFund(position, event)
			if err != nil {
				return out, err
			}
		}
		if future {
			fail("截至日期之后已有该基金交易，请调整截至日期后重新核对")
			continue
		}
		change.PreviousQuantity = strconv.FormatFloat(position.Quantity, 'f', 8, 64)
		change.PreviousCost = strconv.FormatFloat(position.Cost, 'f', 2, 64)
		previousQuantity, _ := new(big.Rat).SetString(change.PreviousQuantity)
		if previousQuantity.Cmp(quantity) == 0 && position.Cost == cost {
			change.Action = "unchanged"
			out.Skipped++
			out.Rows = append(out.Rows, change)
			continue
		}
		if (position.Quantity != 0 || position.Cost != 0) && r.ExistingMode == "skip" {
			change.Action = "skip_existing"
			out.Skipped++
			out.Rows = append(out.Rows, change)
			continue
		}
		if row.Estimated && !r.AcknowledgeEstimated {
			fail("请核对并确认由金额与净值估算的份额")
			continue
		}
		if change.FundID == "" {
			change.FundID, err = saveCatalogTx(tx, "Fund", "", map[string]any{"FundCode": row.Code, "FundName": row.Name, "FundTypeID": 2}, r.Actor, 0)
			if err != nil {
				return out, err
			}
			out.CreatedFunds++
		}
		if r.ImportPrices && row.NAV != "" {
			if !ValidDate(row.NAVDate) || row.NAVDate > r.Date {
				change.PriceAction = "missing_date"
			} else {
				price, priceError := positiveDecimal(row.NAV)
				if priceError != nil {
					fail("正式净值须为正数，最多8位小数")
					continue
				}
				prices, err := queryTx(tx, "SELECT FundPriceID,Price FROM FundPrice WHERE FundID=? AND ChangeDate=? AND isDeleted=0", change.FundID, row.NAVDate)
				if err != nil {
					return out, err
				}
				if len(prices) > 0 {
					change.PriceAction = "keep_existing"
				} else {
					_, err = saveCatalogTx(tx, "FundPrice", "", map[string]any{"FundID": change.FundID, "ChangeDate": row.NAVDate, "Price": price}, r.Actor, 0)
					if err != nil {
						return out, err
					}
					change.PriceAction = "insert"
					out.InsertedPrices++
				}
			}
		}
		change.TransactionID, e = writeOperationTx(tx, Operation{Kind: "fund_adjust", Account: r.Account, Fund: change.FundID, Quantity: row.Quantity, Cost: row.Cost, Date: r.Date, Time: "23:59:59", Remark: "小贝养基持仓导入 · " + strings.TrimSpace(r.SourceName) + " · " + row.Code}, "", r.Actor)
		if e != nil {
			fail(e.Error())
			continue
		}
		out.Imported++
		out.Rows = append(out.Rows, change)
	}
	if preview {
		return out, nil
	}
	if !out.Valid {
		return out, errors.New("持仓核对存在错误，本次未写入任何记录")
	}
	out.Applied = true
	encoded, e := json.Marshal(out)
	if e != nil {
		return out, e
	}
	if e = mutationReceipt(tx, r.Actor, r.RequestID, hash, string(encoded)); e != nil {
		return out, e
	}
	e = tx.Commit()
	return out, e
}
