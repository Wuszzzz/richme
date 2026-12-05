package pixiucore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

type SocialAccountsRequest struct {
	Owner     string `json:"owner"`
	Currency  string `json:"currency"`
	Types     []int  `json:"types"`
	Remark    string `json:"remark"`
	RequestID string `json:"request_id"`
}

func (s *Store) CreateSocialAccounts(ctx context.Context, r SocialAccountsRequest, actor string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	previous, hash, replayed, e := mutationReplay(tx, actor, r.RequestID, []any{"accounts.social", r})
	if e != nil {
		return nil, e
	}
	if replayed {
		var ids []string
		if e = json.Unmarshal([]byte(previous), &ids); e != nil || len(ids) == 0 {
			return nil, errors.New("社保账户创建回执无效，请刷新核对")
		}
		return ids, nil
	}
	if len(r.Types) == 0 || len(r.Types) > 8 || utf8.RuneCountInString(r.Remark) > 2000 {
		return nil, errors.New("请选择1–8项社保类型，备注最多2000字")
	}
	var ownerName string
	if e = tx.QueryRow("SELECT PersonName FROM Person WHERE PersonID=? AND PersonType<>2 AND PersonID<>'PERSON00000000000000000000000000' AND isDeleted=0", r.Owner).Scan(&ownerName); e != nil {
		return nil, errors.New("请选择有效的参保人")
	}
	var exists int
	if e = tx.QueryRow("SELECT 1 FROM Currency WHERE EnAbbr=?", r.Currency).Scan(&exists); e != nil {
		return nil, errors.New("请选择账本中有效的币种")
	}
	var position int64
	if e = tx.QueryRow("SELECT COALESCE(MAX(SortID),0) FROM Account WHERE isDeleted=0").Scan(&position); e != nil {
		return nil, e
	}
	ids, seen := []string{}, map[int]bool{}
	for _, typ := range r.Types {
		if seen[typ] {
			return nil, errors.New("社保类型不能重复")
		}
		seen[typ] = true
		var typeName string
		if e = tx.QueryRow("SELECT InsuretypeName FROM Insuretype WHERE InsuretypeID=? AND ModelCode='InsureSocial'", typ).Scan(&typeName); e != nil {
			return nil, errors.New("请选择有效的社保类型")
		}
		name := []rune(strings.TrimSpace(ownerName) + " · " + strings.TrimSpace(typeName))
		if len(name) > 100 {
			name = name[:100]
		}
		position++
		id, e := saveCatalogTx(tx, "Account", "", map[string]any{"AccountName": string(name), "AccountTypeID": 13, "Currency": r.Currency, "Owner": r.Owner, "Remark": r.Remark, "SortID": position}, actor, 0)
		if e != nil {
			return nil, e
		}
		if _, e = saveCatalogTx(tx, "Insure", "", map[string]any{"AccountID": id, "InsuretypeID": typ}, actor, 0); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	encoded, e := json.Marshal(ids)
	if e != nil {
		return nil, e
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, string(encoded)); e != nil {
		return nil, e
	}
	return ids, tx.Commit()
}
