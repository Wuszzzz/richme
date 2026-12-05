package pixiucore

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode"
)

type AttachmentQuery struct {
	Search, Start, End, Availability, Media, Sort, ETag string
	Limit, Offset                                       int
}

type AttachmentEntry struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Extension        string `json:"extension"`
	MIME             string `json:"mime"`
	Size             int64  `json:"size"`
	Available        bool   `json:"available"`
	Revision         int64  `json:"revision"`
	SHA256           string `json:"sha256"`
	Source           string `json:"source_id"`
	SourceType       int64  `json:"source_type"`
	TransactionAlive bool   `json:"transaction_alive"`
	Date             string `json:"date"`
	Type             string `json:"type"`
	Remark           string `json:"remark"`
}

type AttachmentWorkspace struct {
	Rows      []AttachmentEntry `json:"rows"`
	Total     int               `json:"total"`
	Available int               `json:"available"`
	Missing   int               `json:"missing"`
	Bytes     int64             `json:"bytes"`
	ETag      string            `json:"etag"`
	Limit     int               `json:"limit"`
	Offset    int               `json:"offset"`
}

func validateAttachmentQuery(q AttachmentQuery) error {
	if q.Limit < 1 || q.Limit > 200 || q.Offset < 0 || q.Offset > 1000000 || len([]rune(q.Search)) > 200 {
		return errors.New("附件分页或搜索关键词无效")
	}
	if q.Start != "" && !ValidDate(q.Start) || q.End != "" && !ValidDate(q.End) || q.Start != "" && q.End != "" && q.Start > q.End {
		return errors.New("附件交易日期范围无效")
	}
	if q.Availability != "" && q.Availability != "available" && q.Availability != "missing" || q.Media != "" && q.Media != "image" && q.Media != "pdf" && q.Media != "other" || q.Sort != "" && q.Sort != "date_desc" && q.Sort != "date_asc" && q.Sort != "name" {
		return errors.New("附件筛选或排序无效")
	}
	return nil
}

func attachmentWorkspaceTx(ctx context.Context, tx *sql.Tx, q AttachmentQuery) (AttachmentWorkspace, []AttachmentEntry, error) {
	out := AttachmentWorkspace{Rows: []AttachmentEntry{}, Limit: q.Limit, Offset: q.Offset}
	if e := ensureFiles(tx); e != nil {
		return out, nil, e
	}
	where, args := []string{"a.isDeleted=0"}, []any{}
	for _, filter := range []struct{ value, expr string }{{q.Start, "t.TransDate>=?"}, {q.End, "t.TransDate<=?"}} {
		if filter.value != "" {
			where = append(where, filter.expr)
			args = append(args, filter.value)
		}
	}
	if q.Search != "" {
		term := "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q.Search) + "%"
		where = append(where, `(a.AnnexName LIKE ? ESCAPE '\' OR a.AnnexExtension LIKE ? ESCAPE '\' OR t.Remark LIKE ? ESCAPE '\' OR k.TranstypeName LIKE ? ESCAPE '\')`)
		args = append(args, term, term, term, term)
	}
	if q.Availability == "available" {
		where = append(where, "f.id IS NOT NULL")
	}
	if q.Availability == "missing" {
		where = append(where, "f.id IS NULL")
	}
	image := `((f.id IS NOT NULL AND lower(f.mime) LIKE 'image/%') OR (f.id IS NULL AND lower(a.AnnexExtension) IN ('png','jpg','jpeg','gif','webp','heic','heif','avif','bmp','svg')))`
	pdf := `((f.id IS NOT NULL AND lower(f.mime)='application/pdf') OR (f.id IS NULL AND lower(a.AnnexExtension)='pdf'))`
	switch q.Media {
	case "image":
		where = append(where, image)
	case "pdf":
		where = append(where, pdf)
	case "other":
		where = append(where, "NOT "+image+" AND NOT "+pdf)
	}
	order := "COALESCE(t.TransDate,'') DESC,COALESCE(t.TransTime,'') DESC,a.AnnexID"
	if q.Sort == "date_asc" {
		order = "COALESCE(t.TransDate,'') ASC,COALESCE(t.TransTime,'') ASC,a.AnnexID"
	}
	if q.Sort == "name" {
		order = "a.AnnexName COLLATE NOCASE,a.AnnexID"
	}
	rows, e := tx.QueryContext(ctx, `SELECT a.AnnexID,a.AnnexName,a.AnnexExtension,COALESCE(f.mime,''),COALESCE(length(f.content),0),f.id IS NOT NULL,COALESCE(v.revision,0),COALESCE(f.sha256,''),a.SourceKeyID,a.AnnexSourceID,CASE WHEN t.TransID IS NOT NULL AND t.isDeleted=0 THEN 1 ELSE 0 END,COALESCE(t.TransDate,''),COALESCE(k.TranstypeName,''),COALESCE(t.Remark,'') FROM Annex a LEFT JOIN _ledger_files f ON f.id=a.AnnexID LEFT JOIN _ledger_versions v ON v.object_name='Annex' AND v.object_id=a.AnnexID LEFT JOIN Trans t ON a.AnnexSourceID=0 AND t.TransID=a.SourceKeyID LEFT JOIN Transtype k ON k.TranstypeID=t.TranstypeID WHERE `+strings.Join(where, " AND ")+" ORDER BY "+order, args...)
	if e != nil {
		return out, nil, e
	}
	all := []AttachmentEntry{}
	for rows.Next() {
		var entry AttachmentEntry
		if e = rows.Scan(&entry.ID, &entry.Name, &entry.Extension, &entry.MIME, &entry.Size, &entry.Available, &entry.Revision, &entry.SHA256, &entry.Source, &entry.SourceType, &entry.TransactionAlive, &entry.Date, &entry.Type, &entry.Remark); e != nil {
			rows.Close()
			return out, nil, e
		}
		all = append(all, entry)
		out.Bytes += entry.Size
		if entry.Available {
			out.Available++
		} else {
			out.Missing++
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, nil, e
	}
	out.Total = len(all)
	encoded, e := json.Marshal(all)
	if e != nil {
		return out, nil, e
	}
	digest := sha256.Sum256(encoded)
	out.ETag = hex.EncodeToString(digest[:])
	if q.Offset < len(all) {
		end := q.Offset + q.Limit
		if end > len(all) {
			end = len(all)
		}
		out.Rows = all[q.Offset:end]
	}
	return out, all, nil
}

func (s *Store) AttachmentWorkspace(ctx context.Context, q AttachmentQuery) (AttachmentWorkspace, error) {
	if e := validateAttachmentQuery(q); e != nil {
		return AttachmentWorkspace{}, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return AttachmentWorkspace{}, e
	}
	defer tx.Rollback()
	out, _, e := attachmentWorkspaceTx(ctx, tx, q)
	return out, e
}

// Export is spooled by the caller before sending HTTP headers, so a missing or
// corrupt file cannot leave a seemingly successful, truncated ZIP download.
func (s *Store) ExportAttachmentWorkspace(ctx context.Context, q AttachmentQuery, out io.Writer) error {
	if e := validateAttachmentQuery(q); e != nil {
		return e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	workspace, all, e := attachmentWorkspaceTx(ctx, tx, q)
	if e != nil {
		return e
	}
	if q.ETag == "" || q.ETag != workspace.ETag {
		return ErrConflict
	}
	if workspace.Bytes > 512<<20 || workspace.Total > 10000 {
		return errors.New("单次附件下载最多512 MB或10000项，请缩小筛选范围")
	}
	archive := zip.NewWriter(out)
	manifest := [][]string{{"附件编号", "原文件名", "交易日期", "交易类型", "备注", "来源编号", "原账目可查看", "文件状态", "字节数", "SHA256", "压缩包内文件"}}
	for index, entry := range all {
		if e = ctx.Err(); e != nil {
			return e
		}
		path, status := "", "原文件尚未迁入"
		if entry.Available {
			var content []byte
			if e = tx.QueryRowContext(ctx, "SELECT content FROM _ledger_files WHERE id=?", entry.ID).Scan(&content); e != nil {
				return e
			}
			digest := sha256.Sum256(content)
			if int64(len(content)) != entry.Size || hex.EncodeToString(digest[:]) != entry.SHA256 {
				return errors.New("附件内容校验失败，下载已停止：" + entry.Name)
			}
			name := filepath.Base(strings.ReplaceAll(entry.Name, "\\", "/"))
			name = strings.Map(func(r rune) rune {
				if unicode.IsControl(r) {
					return -1
				}
				return r
			}, name)
			if name == "" || name == "." || name == "/" {
				name = "附件"
			}
			name = string([]rune(name)[:min(len([]rune(name)), 200)])
			path = fmt.Sprintf("files/%06d-%s", index+1, name)
			file, err := archive.Create(path)
			if err != nil {
				return err
			}
			if _, e = file.Write(content); e != nil {
				return e
			}
			status = "已包含"
		}
		alive := "否"
		if entry.TransactionAlive {
			alive = "是"
		}
		manifest = append(manifest, []string{entry.ID, entry.Name, entry.Date, entry.Type, entry.Remark, entry.Source, alive, status, fmt.Sprint(entry.Size), entry.SHA256, path})
	}
	file, e := archive.Create("附件清单.csv")
	if e != nil {
		return e
	}
	if _, e = io.WriteString(file, "\xef\xbb\xbf"); e != nil {
		return e
	}
	csvOut := csv.NewWriter(file)
	for _, record := range manifest {
		for index, value := range record {
			if trimmed := strings.TrimLeftFunc(value, unicode.IsSpace); strings.HasPrefix(trimmed, "=") || strings.HasPrefix(trimmed, "+") || strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "@") {
				record[index] = "'" + value
			}
		}
		if e = csvOut.Write(record); e != nil {
			return e
		}
	}
	csvOut.Flush()
	if e = csvOut.Error(); e != nil {
		return e
	}
	return archive.Close()
}
