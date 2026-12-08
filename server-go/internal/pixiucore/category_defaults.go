package pixiucore

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// This template contains only category names, Unicode emoji and search initials.
// It contains no source book IDs, transactions, timestamps or application artwork.
//
//go:embed category_defaults.json
var categoryDefaultsBytes []byte

type defaultCategory struct {
	Name     string            `json:"name"`
	Icon     string            `json:"icon"`
	Pinyin   string            `json:"pinyin"`
	Type     int               `json:"type,omitempty"`
	Children []defaultCategory `json:"children,omitempty"`
}

var categoryDefaults struct {
	Version    string            `json:"version"`
	Categories []defaultCategory `json:"categories"`
}

func init() {
	if err := json.Unmarshal(categoryDefaultsBytes, &categoryDefaults); err != nil {
		panic(err)
	}
}

func defaultCategoryID(path string) string {
	h := sha256.Sum256([]byte("richme/categories/" + path))
	return "RM" + strings.ToUpper(hex.EncodeToString(h[:15]))
}

// Install once per book, inside the caller's transaction. Match existing entries
// by direction and full parent path; never rewrite user records. Deleted/hidden
// branches and ambiguous names are deliberately left alone. Stable IDs also
// preserve renamed/moved template entries if an exported book loses its marker.
func seedCategoryDefaults(tx *sql.Tx) error {
	var version string
	err := tx.QueryRow("SELECT value FROM _ledger_meta WHERE key='category_defaults_version'").Scan(&version)
	if err == nil {
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	rows, err := queryTx(tx, "SELECT * FROM Subject")
	if err != nil {
		return err
	}
	byID := map[string]map[string]any{}
	for _, row := range rows {
		byID[stringsTrim(row["SubjectID"])] = row
	}
	added := 0
	var visit func(defaultCategory, string, string, int) error
	visit = func(item defaultCategory, parent, path string, kind int) error {
		path += "/" + item.Name
		id := defaultCategoryID(path)
		row := byID[id]
		if row != nil && (parseInt(row["SubjectType"]) != int64(kind) || categoryParent(row["SubjectFID"]) != parent || stringsTrim(row["SubjectName"]) != item.Name) {
			return nil
		}
		if row == nil {
			matches := []map[string]any{}
			for _, candidate := range rows {
				if parseInt(candidate["SubjectType"]) == int64(kind) && categoryParent(candidate["SubjectFID"]) == parent && stringsTrim(candidate["SubjectName"]) == item.Name {
					matches = append(matches, candidate)
				}
			}
			if len(matches) > 1 {
				return nil
			}
			if len(matches) == 1 {
				row = matches[0]
				id = stringsTrim(row["SubjectID"])
			}
		}
		if row != nil {
			if parseInt(row["isDeleted"]) != 0 || parseInt(row["isHide"]) != 0 || parseInt(row["isSystem"]) != 0 {
				return nil
			}
		} else {
			var order int
			if err := tx.QueryRow("SELECT COALESCE(MAX(SortID),0)+1 FROM Subject WHERE SubjectType=? AND COALESCE(NULLIF(SubjectFID,''),?)=?", kind, noCategory, parent).Scan(&order); err != nil {
				return err
			}
			row = map[string]any{"SubjectID": id, "SubjectFID": parent, "SubjectType": kind,
				"SubjectName": item.Name, "SubjectNamePY": item.Pinyin, "SubjectIcon": item.Icon,
				"SubjectIconSymbol": item.Icon, "SubjectIconSymbolEnable": 1, "SortID": order}
			if err := insert(tx, "Subject", row); err != nil {
				return fmt.Errorf("initialize category %s: %w", item.Name, err)
			}
			if _, err := tx.Exec("INSERT INTO _ledger_versions VALUES('Subject',?,1)", id); err != nil {
				return err
			}
			added++
		}
		for _, child := range item.Children {
			if err := visit(child, id, path, kind); err != nil {
				return err
			}
		}
		return nil
	}
	for _, item := range categoryDefaults.Categories {
		if err := visit(item, noCategory, fmt.Sprint(item.Type), item.Type); err != nil {
			return err
		}
	}
	if added > 0 {
		if err := Audit(tx, "system", "categories.initialize", "daily-defaults:v"+categoryDefaults.Version); err != nil {
			return err
		}
	}
	_, err = tx.Exec("INSERT INTO _ledger_meta VALUES('category_defaults_version',?)", categoryDefaults.Version)
	return err
}
