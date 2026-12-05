package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type TagLinkItem struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

type TagLinkMutation struct {
	Target    string        `json:"target"`
	Action    string        `json:"action"`
	Items     []TagLinkItem `json:"items"`
	Tags      []string      `json:"tags"`
	ETag      string        `json:"etag"`
	RequestID string        `json:"request_id"`
}

type TagLinkRow struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Before  []string `json:"before"`
	After   []string `json:"after"`
	Changed bool     `json:"changed"`
}

type TagLinkPreview struct {
	Rows    []TagLinkRow `json:"rows"`
	Total   int          `json:"total"`
	Changed int          `json:"changed"`
	ETag    string       `json:"etag"`
}

type tagLinkWrite struct {
	table, id, tags string
}

func tagLinkTags(old string, action string, tags []string) string {
	result := []string{}
	seen := map[string]bool{}
	for _, id := range splitNonempty(old) {
		if action == "clear" || action == "remove" && containsName(tags, id) || seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, id)
	}
	if action == "add" {
		for _, id := range tags {
			if !seen[id] {
				seen[id] = true
				result = append(result, id)
			}
		}
	}
	return strings.Join(result, ",")
}

func tagLinkPreviewTx(tx *sql.Tx, r TagLinkMutation) (TagLinkPreview, [][]tagLinkWrite, error) {
	out := TagLinkPreview{Rows: []TagLinkRow{}}
	if !containsName([]string{"Account", "Trans"}, r.Target) || !containsName([]string{"add", "remove", "clear"}, r.Action) || len(r.Items) < 1 || len(r.Items) > 1000 || len(r.Tags) > 100 || r.Action == "clear" && len(r.Tags) != 0 || r.Action != "clear" && len(r.Tags) == 0 {
		return out, nil, errors.New("请选择 1–1000 个账户或账目、操作及最多 100 个标签")
	}
	seenTags := map[string]bool{}
	for _, id := range r.Tags {
		if id == "" || len(id) > 100 || strings.Contains(id, ",") || seenTags[id] {
			return out, nil, errors.New("标签无效或重复")
		}
		seenTags[id] = true
		if r.Action == "add" {
			if e := activeObject(tx, "Tag", "TagID", id); e != nil {
				return out, nil, errors.New("要添加的标签已失效，请刷新后重新选择")
			}
		}
	}
	seen, snapshots, writes := map[string]bool{}, []any{}, [][]tagLinkWrite{}
	for _, item := range r.Items {
		if item.ID == "" || len(item.ID) > 100 || seen[item.ID] || item.Revision < 0 {
			return out, nil, errors.New("所选资料无效或重复")
		}
		seen[item.ID] = true
		pk := r.Target + "ID"
		rows, e := queryTx(tx, "SELECT t.*,COALESCE(v.revision,0) AS _revision FROM "+Ident(r.Target)+" t LEFT JOIN _ledger_versions v ON v.object_name=? AND v.object_id=t."+Ident(pk)+" WHERE t."+Ident(pk)+"=? AND t.isDeleted=0", r.Target, item.ID)
		if e != nil {
			return out, nil, e
		}
		if len(rows) != 1 {
			return out, nil, errors.New("所选账户或账目已失效，请刷新后重选")
		}
		row := rows[0]
		if parseInt(row["_revision"]) != item.Revision {
			return out, nil, ErrConflict
		}
		if r.Target == "Account" && (parseInt(row["isSystem"]) != 0 || parseInt(row["AccountTypeID"]) == 0) {
			return out, nil, errors.New("系统账户不可修改标签")
		}
		if r.Target == "Trans" {
			if e = ensureTransactionEditable(tx, item.ID); e != nil {
				return out, nil, e
			}
		}
		name := stringsTrim(row["AccountName"])
		if r.Target == "Trans" {
			name = stringsTrim(row["TransDate"]) + " " + stringsTrim(row["Remark"])
		}
		preview := TagLinkRow{ID: item.ID, Name: name, Before: []string{}, After: []string{}}
		changes := []tagLinkWrite{}
		collect := func(table, id, old string) error {
			next := tagLinkTags(old, r.Action, r.Tags)
			if len(next) > 10000 {
				return errors.New("标签合计内容过长，请减少标签")
			}
			for _, spec := range []struct {
				text string
				ids  *[]string
			}{{old, &preview.Before}, {next, &preview.After}} {
				for _, tag := range splitNonempty(spec.text) {
					if !containsName(*spec.ids, tag) {
						*spec.ids = append(*spec.ids, tag)
					}
				}
			}
			if next != old {
				changes = append(changes, tagLinkWrite{table, id, next})
			}
			return nil
		}
		if e = collect(r.Target, item.ID, stringsTrim(row["Tags"])); e != nil {
			return out, nil, e
		}
		snapshots = append(snapshots, row)
		// Split transactions report tags from each detail, so apply the same set
		// operation to every live detail while preserving its other tags.
		if r.Target == "Trans" {
			body, e := operationTagSnapshotTx(tx, item.ID, false)
			if e != nil {
				return out, nil, e
			}
			snapshots = append(snapshots, body)
			details, e := queryTx(tx, "SELECT * FROM TransMulti WHERE TransID=? AND isDeleted=0 ORDER BY TransMultiID", item.ID)
			if e != nil {
				return out, nil, e
			}
			snapshots = append(snapshots, details)
			for _, detail := range details {
				if e = collect("TransMulti", stringsTrim(detail["TransMultiID"]), stringsTrim(detail["Tags"])); e != nil {
					return out, nil, e
				}
			}
		}
		preview.Changed = len(changes) > 0
		if preview.Changed {
			out.Changed++
		}
		out.Rows = append(out.Rows, preview)
		writes = append(writes, changes)
	}
	out.Total = len(out.Rows)
	r.ETag, r.RequestID = "", ""
	data, e := json.Marshal([]any{r, snapshots})
	if e != nil {
		return out, nil, e
	}
	hash := sha256.Sum256(data)
	out.ETag = hex.EncodeToString(hash[:])
	return out, writes, nil
}

func (s *Store) PreviewTagLinks(ctx context.Context, r TagLinkMutation) (TagLinkPreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return TagLinkPreview{}, e
	}
	defer tx.Rollback()
	result, _, e := tagLinkPreviewTx(tx, r)
	return result, e
}

func (s *Store) MutateTagLinks(ctx context.Context, r TagLinkMutation, actor string) (TagLinkPreview, error) {
	out := TagLinkPreview{}
	if r.ETag == "" || r.RequestID == "" || len(r.RequestID) > 100 {
		return out, errors.New("请先预览标签修改")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	result, hash, replayed, e := mutationReplay(tx, actor, r.RequestID, []any{"tags.links", r})
	if e != nil {
		return out, e
	}
	if replayed {
		e = json.Unmarshal([]byte(result), &out)
		return out, e
	}
	out, writes, e := tagLinkPreviewTx(tx, r)
	if e != nil {
		return out, e
	}
	if out.ETag != r.ETag {
		return out, ErrConflict
	}
	for i, changes := range writes {
		if len(changes) == 0 {
			continue
		}
		for _, change := range changes {
			if _, e = tx.Exec("UPDATE "+Ident(change.table)+" SET Tags=?,CloudSign=1,ModifyDate=? WHERE "+Ident(change.table+"ID")+"=?", change.tags, time.Now().UnixMilli(), change.id); e != nil {
				return out, e
			}
			if change.table == "TransMulti" {
				if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES('TransMulti',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", change.id); e != nil {
					return out, e
				}
			}
		}
		id := r.Items[i].ID
		if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES(?,?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", r.Target, id); e != nil {
			return out, e
		}
		action := "catalog.update:Account"
		if r.Target == "Trans" {
			action = "transaction.update"
			if _, e = operationTagSnapshotTx(tx, id, true); e != nil {
				return out, e
			}
		}
		if e = Audit(tx, actor, action, id); e != nil {
			return out, e
		}
	}
	encoded, e := json.Marshal(out)
	if e != nil {
		return out, fmt.Errorf("encode tag result: %w", e)
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, string(encoded)); e != nil {
		return out, e
	}
	return out, tx.Commit()
}
