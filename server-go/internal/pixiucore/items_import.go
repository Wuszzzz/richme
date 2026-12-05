package pixiucore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type ItemCatalogLine struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	Currency string `json:"currency"`
	Unit     string `json:"unit"`
	Remark   string `json:"remark"`
}
type ItemCatalogImport struct {
	Rows             []ItemCatalogLine `json:"rows"`
	CreateCategories bool              `json:"create_categories"`
	RequestID        string            `json:"request_id"`
}
type ItemImportResult struct {
	Added   int      `json:"added"`
	Skipped int      `json:"skipped"`
	IDs     []string `json:"ids"`
}

func (s *Store) ImportItems(ctx context.Context, actor string, r ItemCatalogImport) (ItemImportResult, error) {
	out := ItemImportResult{IDs: []string{}}
	if len(r.Rows) < 1 || len(r.Rows) > 1000 {
		return out, errors.New("每次请导入 1–1,000 件物品资料")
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
	previous, hash, replay, e := mutationReplay(tx, actor, r.RequestID, []any{"items.import", r})
	if e != nil {
		return out, e
	}
	if replay {
		if e = json.Unmarshal([]byte(previous), &out); e != nil {
			return out, e
		}
		return out, nil
	}
	seen := map[string]bool{}
	for index, row := range r.Rows {
		row.Name = strings.TrimSpace(row.Name)
		row.Category = strings.TrimSpace(row.Category)
		row.Currency = strings.TrimSpace(row.Currency)
		row.Unit = strings.TrimSpace(row.Unit)
		fail := func(message string) (ItemImportResult, error) {
			return ItemImportResult{}, fmt.Errorf("第 %d 行：%s", index+1, message)
		}
		if row.Name == "" || len([]rune(row.Name)) > 100 || len([]rune(row.Category)) > 100 || len([]rune(row.Unit)) > 20 || len([]rune(row.Remark)) > 2000 {
			return fail("名称、分类、单位或备注长度无效")
		}
		key := row.Name + "\x00" + row.Currency
		if seen[key] {
			return fail("本次资料中存在同名同币种物品")
		}
		seen[key] = true
		var n int
		if e = tx.QueryRow("SELECT COUNT(*) FROM Currency WHERE EnAbbr=?", row.Currency).Scan(&n); e != nil {
			return out, e
		}
		if n != 1 {
			return fail("币种不存在")
		}
		existing, e := queryTx(tx, "SELECT SkuID,SkutypeID,Unit,Remark FROM Sku WHERE SkuName=? AND Currency=? AND isDeleted=0", row.Name, row.Currency)
		if e != nil {
			return out, e
		}
		if len(existing) > 1 {
			return fail("账本中有多个同名同币种物品，请先核对")
		}
		categoryID := ""
		if row.Category != "" {
			categories, e := queryTx(tx, "SELECT SkutypeID FROM Skutype WHERE SkutypeName=? AND isDeleted=0", row.Category)
			if e != nil {
				return out, e
			}
			if len(categories) > 1 {
				return fail("分类名称有多个匹配，请先核对")
			}
			if len(categories) == 1 {
				categoryID = fmt.Sprint(categories[0]["SkutypeID"])
			} else {
				if !r.CreateCategories {
					return fail("分类不存在，请先创建或开启自动创建分类")
				}
				categoryID, e = saveCatalogTx(tx, "Skutype", "", map[string]any{"SkutypeName": row.Category}, actor, 0)
				if e != nil {
					return out, e
				}
			}
		}
		if len(existing) == 1 {
			item := existing[0]
			if fmt.Sprint(item["SkutypeID"]) != categoryID || fmt.Sprint(item["Unit"]) != row.Unit || fmt.Sprint(item["Remark"]) != row.Remark {
				return fail("同名同币种物品已存在且资料不同，请使用编辑功能核对")
			}
			out.Skipped++
			continue
		}
		id, e := saveCatalogTx(tx, "Sku", "", map[string]any{"SkuName": row.Name, "SkutypeID": categoryID, "Currency": row.Currency, "Unit": row.Unit, "Remark": row.Remark}, actor, 0)
		if e != nil {
			return out, fmt.Errorf("第 %d 行：%w", index+1, e)
		}
		out.Added++
		out.IDs = append(out.IDs, id)
	}
	body, e := json.Marshal(out)
	if e != nil {
		return out, e
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, string(body)); e != nil {
		return out, e
	}
	return out, tx.Commit()
}
