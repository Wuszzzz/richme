package pixiucore

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
)

type Snapshot struct {
	BookEmoji     string           `json:"book_emoji,omitempty"`
	ProductData   []TableData      `json:"product_data,omitempty"`
	ActionEffects []ActionEffect   `json:"action_effects,omitempty"`
	BudgetRules   []BudgetRule     `json:"budget_rules,omitempty"`
	Schedules     []Schedule       `json:"schedules,omitempty"`
	Files         []AttachmentData `json:"files,omitempty"`
	Format        string           `json:"format"`
	Version       string           `json:"version"`
	SchemaHash    string           `json:"schema_sha256"`
	Tables        []TableData      `json:"tables"`
	Checks        []ViewCheck      `json:"checks"`
}
type ViewCheck struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Rows    int      `json:"rows"`
	SHA256  string   `json:"sha256"`
}
type TableData struct {
	Name    string              `json:"name"`
	Columns []string            `json:"columns"`
	Rows    [][]json.RawMessage `json:"rows"`
	SHA256  string              `json:"sha256"`
}
type ImportReport struct {
	VerifiedViews       int               `json:"verified_view_results"`
	Tables              int               `json:"tables"`
	Rows                int               `json:"rows"`
	Verified            int               `json:"verified_tables"`
	Views               int               `json:"views"`
	ViewErrors          map[string]string `json:"view_errors"`
	AttachmentsIncluded bool              `json:"attachments_included"`
}

func DecodeSnapshot(r io.Reader) (Snapshot, error) {
	var snap Snapshot
	d := json.NewDecoder(io.LimitReader(r, 512<<20))
	d.DisallowUnknownFields()
	if e := d.Decode(&snap); e != nil {
		return snap, e
	}
	if e := d.Decode(new(any)); e != io.EOF {
		return snap, errors.New("snapshot has trailing content")
	}
	if snap.Format != "pixiu-portable-v1" || snap.Version != Schema.Version || snap.SchemaHash != SchemaHash() {
		return snap, errors.New("source schema does not match the verified version")
	}
	return snap, nil
}
func (s *Store) Import(ctx context.Context, snap Snapshot, actor string) (ImportReport, error) {
	report := ImportReport{ViewErrors: map[string]string{}}
	if snap.Format != "pixiu-portable-v1" || snap.SchemaHash != SchemaHash() {
		return report, errors.New("schema mismatch")
	}
	s.mu.Lock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		s.mu.Unlock()
		return report, e
	}
	ok := false
	defer func() {
		if !ok {
			tx.Rollback()
			s.mu.Unlock()
		}
	}()
	seen := map[string]bool{}
	for _, table := range snap.Tables {
		o, exists := Objects[table.Name]
		if !exists || o.Type != "table" || seen[table.Name] {
			return report, errors.New("unknown or repeated table")
		}
		seen[table.Name] = true
		if len(table.Columns) != len(o.Columns) {
			return report, fmt.Errorf("column count differs for %s", table.Name)
		}
		cols := []string{}
		for i, c := range table.Columns {
			if c != o.Columns[i].Name {
				return report, fmt.Errorf("column order differs for %s", table.Name)
			}
			cols = append(cols, Ident(c))
		}
		var existing int
		if e = tx.QueryRow("SELECT COUNT(*) FROM " + Ident(table.Name)).Scan(&existing); e != nil || existing != 0 {
			return report, errors.New("import destination must be empty")
		}
		marks := make([]byte, 0, len(cols)*2)
		for range cols {
			if len(marks) > 0 {
				marks = append(marks, ',')
			}
			marks = append(marks, '?')
		}
		stmt, e := tx.Prepare("INSERT INTO " + Ident(table.Name) + " (" + join(cols) + ") VALUES (" + string(marks) + ")")
		if e != nil {
			return report, e
		}
		for _, row := range table.Rows {
			if len(row) != len(cols) {
				stmt.Close()
				return report, errors.New("malformed row")
			}
			args := make([]any, len(row))
			for i, raw := range row {
				args[i], e = decodeCell(raw, o.Columns[i])
				if e != nil {
					stmt.Close()
					return report, fmt.Errorf("invalid value in %s.%s", table.Name, o.Columns[i].Name)
				}
			}
			if _, e = stmt.Exec(args...); e != nil {
				stmt.Close()
				return report, fmt.Errorf("import failed in %s", table.Name)
			}
		}
		stmt.Close()
		report.Tables++
		report.Rows += len(table.Rows)
	}
	for name, o := range Objects {
		if o.Type == "table" && !seen[name] {
			return report, fmt.Errorf("missing table %s", name)
		}
	}
	for _, table := range snap.Tables {
		hash, count, e := ContentHash(tx, table.Name, table.Columns)
		if e != nil || hash != table.SHA256 || count != len(table.Rows) {
			return report, fmt.Errorf("content verification failed for %s", table.Name)
		}
		report.Verified++
	}
	if e = importProductData(tx, snap.ProductData, actor); e != nil {
		return report, e
	}
	for _, check := range snap.Checks {
		o, exists := Objects[check.Name]
		if !exists || o.Type != "view" {
			return report, errors.New("unknown comparison view")
		}
		for _, col := range check.Columns {
			if !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(col) {
				return report, errors.New("invalid comparison column")
			}
		}
		hash, count, e := ContentHash(tx, check.Name, check.Columns)
		if e != nil || hash != check.SHA256 || count != check.Rows {
			return report, fmt.Errorf("calculation comparison failed for %s", check.Name)
		}
		report.VerifiedViews++
	}
	report.ViewErrors = map[string]string{}
	for name, o := range Objects {
		if o.Type != "view" {
			continue
		}
		rows, e := tx.QueryContext(ctx, "SELECT * FROM "+Ident(name)+" LIMIT 0")
		if e != nil {
			report.ViewErrors[name] = e.Error()
		} else {
			rows.Close()
		}
	}
	for _, o := range Objects {
		if o.Type == "view" {
			report.Views++
		}
	}
	if len(report.ViewErrors) > 0 {
		return report, errors.New("one or more native views could not compile")
	}
	if e = importActionEffects(tx, snap.ActionEffects); e != nil {
		return report, e
	}
	if e = importBudgetRules(tx, snap.BudgetRules, actor); e != nil {
		return report, e
	}
	if e = importSchedules(tx, snap.Schedules, actor); e != nil {
		return report, e
	}
	if e = importFiles(tx, snap.Files); e != nil {
		return report, e
	}
	report.AttachmentsIncluded = len(snap.Files) > 0
	if e = Audit(tx, actor, "import.complete", "all"); e != nil {
		return report, e
	}
	if e = tx.Commit(); e != nil {
		return report, e
	}
	ok = true
	s.mu.Unlock()
	return report, nil
}
func join(v []string) string {
	out := ""
	for i, s := range v {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}
func decodeCell(raw json.RawMessage, c Column) (any, error) {
	if string(raw) == "null" {
		if c.NotNull != 0 {
			return nil, errors.New("null in required field")
		}
		return nil, nil
	}
	var v any
	d := json.NewDecoder(rawReader(raw))
	d.UseNumber()
	if e := d.Decode(&v); e != nil {
		return nil, e
	}
	switch v := v.(type) {
	case map[string]any:
		if len(v) != 1 {
			return nil, errors.New("invalid binary cell")
		}
		for k, x := range v {
			str, ok := x.(string)
			if !ok {
				return nil, errors.New("invalid binary cell")
			}
			b, e := base64.StdEncoding.DecodeString(str)
			if e != nil {
				return nil, e
			}
			if k == "$blob" {
				return b, nil
			}
			if k == "$text" {
				return string(b), nil
			}
		}
		return nil, errors.New("invalid binary cell")
	case json.Number:
		if n, e := strconv.ParseInt(v.String(), 10, 64); e == nil {
			return n, nil
		}
		return strconv.ParseFloat(v.String(), 64)
	case string:
		return v, nil
	default:
		return nil, errors.New("unsupported value")
	}
}

type byteReader struct{ b []byte }

func rawReader(b []byte) *byteReader { return &byteReader{b} }
func (r *byteReader) Read(p []byte) (int, error) {
	if len(r.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.b)
	r.b = r.b[n:]
	return n, nil
}
