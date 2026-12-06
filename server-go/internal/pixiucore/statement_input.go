package pixiucore

import (
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

type StatementSheet struct {
	Name   string `json:"name"`
	Hidden bool   `json:"hidden"`
}
type StatementInspection struct {
	Headers   []string         `json:"headers"`
	HeaderRow int              `json:"header_row"`
	Delimiter string           `json:"delimiter"`
	Columns   map[string]int   `json:"columns"`
	Rows      int              `json:"rows"`
	Samples   [][]string       `json:"samples"`
	Sheets    []StatementSheet `json:"sheets,omitempty"`
	Sheet     string           `json:"sheet,omitempty"`
	Issue     string           `json:"issue,omitempty"`
}
type statementData struct {
	records   [][]string
	delimiter string
	sheets    []StatementSheet
	sheet     string
}

func statementInput(r StatementRequest) ([]statementData, error) {
	if (r.CSV == "") == (r.XLSX == "") {
		return nil, errors.New("请选择一份 CSV 文本或 XLSX 文件")
	}
	if r.XLSX != "" {
		if r.Delimiter != "" {
			return nil, errors.New("Excel 工作表不使用分隔符")
		}
		data, e := readXLSXStatement(r.XLSX, r.Sheet)
		return []statementData{data}, e
	}
	if len(r.CSV) > 8<<20 {
		return nil, errors.New("账单内容超过 8 MB")
	}
	if r.Sheet != "" {
		return nil, errors.New("CSV 不使用工作表名称")
	}
	delimiters := []rune{',', '\t', ';'}
	if r.Delimiter != "" {
		if r.Delimiter == "tab" {
			r.Delimiter = "\t"
		}
		chars := []rune(r.Delimiter)
		if len(chars) != 1 || !strings.ContainsRune(",\t;", chars[0]) {
			return nil, errors.New("分隔符只支持逗号、制表符和分号")
		}
		delimiters = chars
	}
	variants := []statementData{}
	for _, delimiter := range delimiters {
		reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(r.CSV, "\ufeff")))
		reader.FieldsPerRecord = -1
		reader.LazyQuotes = true
		reader.Comma = delimiter
		records := [][]string{}
		failed := false
		for {
			row, e := reader.Read()
			if e == io.EOF {
				break
			}
			if e != nil {
				failed = true
				break
			}
			records = append(records, row)
			if len(records) > 10020 {
				return nil, errors.New("单次导入最多 10000 行及 20 行说明")
			}
		}
		if !failed {
			variants = append(variants, statementData{records: records, delimiter: string(delimiter)})
		}
	}
	return variants, nil
}
func statementMatch(r StatementRequest, variants []statementData) (statementData, int, map[string]int, error) {
	bestScore, bestHeader := -1, -1
	var best statementData
	var bestColumns map[string]int
	for _, data := range variants {
		for i, record := range data.records {
			if r.HeaderRow != nil && i != *r.HeaderRow {
				continue
			}
			cols := statementColumns(record)
			_, date := cols["date"]
			_, amount := cols["amount"]
			_, in := cols["in"]
			_, out := cols["out"]
			_, quantity := cols["quantity"]
			_, interest := cols["interest"]
			_, kind := cols["kind"]
			if r.HeaderRow == nil && (!date || !amount && !in && !out && !quantity && !(interest && kind)) {
				continue
			}
			if len(record) < 2 {
				continue
			}
			score := len(cols)*100 + len(record)
			if score > bestScore {
				bestScore, bestHeader, best, bestColumns = score, i, data, cols
			}
			if r.HeaderRow == nil {
				break
			}
		}
	}
	if bestHeader < 0 {
		return best, 0, nil, errors.New("未找到日期和金额表头，请选择正确工作表、表头行或分隔符")
	}
	if len(best.records)-bestHeader-1 > 10000 {
		return best, 0, nil, errors.New("单次导入最多 10000 行")
	}
	if r.Columns != nil {
		bestColumns = map[string]int{}
		for name, index := range r.Columns {
			if _, ok := statementAliases[name]; !ok {
				return best, 0, nil, errors.New("未知的账单字段映射")
			}
			if index < 0 || index >= len(best.records[bestHeader]) {
				return best, 0, nil, errors.New("字段映射列超出表头范围")
			}
			bestColumns[name] = index
		}
	}
	return best, bestHeader, bestColumns, nil
}
func statementRecords(r StatementRequest) ([][]string, int, map[string]int, string, error) {
	variants, e := statementInput(r)
	if e != nil {
		return nil, 0, nil, "", e
	}
	data, header, cols, e := statementMatch(r, variants)
	return data.records, header, cols, data.delimiter, e
}
func InspectStatement(r StatementRequest) (StatementInspection, error) {
	variants, e := statementInput(r)
	if e != nil {
		if r.XLSX != "" && len(variants) == 1 && len(variants[0].sheets) > 0 {
			data := variants[0]
			return StatementInspection{Headers: []string{}, Samples: [][]string{}, Columns: map[string]int{}, Sheets: data.sheets, Sheet: data.sheet, Issue: e.Error()}, nil
		}
		return StatementInspection{}, e
	}
	data, header, cols, e := statementMatch(r, variants)
	if e != nil {
		// A valid workbook may open on a cover sheet. Keep its sheet chooser usable.
		if r.XLSX != "" && len(variants) == 1 && r.Columns == nil {
			data = variants[0]
			return StatementInspection{Headers: []string{}, Samples: [][]string{}, Columns: map[string]int{}, Sheets: data.sheets, Sheet: data.sheet, Issue: e.Error()}, nil
		}
		return StatementInspection{}, e
	}
	end := header + 6
	if end > len(data.records) {
		end = len(data.records)
	}
	return StatementInspection{Headers: data.records[header], HeaderRow: header, Delimiter: data.delimiter, Columns: cols, Rows: len(data.records) - header - 1, Samples: data.records[header+1 : end], Sheets: data.sheets, Sheet: data.sheet}, nil
}
func statementKind(source, value, defaultKind string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		if defaultKind == "" {
			defaultKind = "expense"
		}
		return defaultKind, nil
	}
	if _, ok := operationTypes[value]; ok {
		return value, nil
	}
	for _, workflow := range workflows {
		if workflow.Name == value || workflow.Kind == value {
			return workflow.Kind, nil
		}
	}
	common := map[string]string{"支出": "expense", "借": "expense", "借方": "expense", "收入": "income", "贷": "income", "贷方": "income", "转账": "transfer", "退款": "refund", "收入退款": "refund", "支出退款": "refund"}
	if kind := common[value]; kind != "" {
		return kind, nil
	}
	family := map[string]map[string]string{
		"security": {"买入": "security_buy", "股票买入": "security_buy", "证券买入": "security_buy", "卖出": "security_sell", "股票卖出": "security_sell", "证券卖出": "security_sell", "红利": "security_dividend", "股息": "security_dividend", "现金红利": "security_dividend"},
		"fund":     {"申购": "fund_buy", "认购": "fund_buy", "买入": "fund_buy", "赎回": "fund_sell", "卖出": "fund_sell", "现金红利": "fund_dividend", "分红": "fund_dividend", "红利再投": "fund_reinvest", "红利再投资": "fund_reinvest"},
		"money":    {"申购": "money_buy", "买入": "money_buy", "赎回": "money_sell", "卖出": "money_sell", "收益": "money_dividend", "分红": "money_dividend", "红利再投": "money_dividend", "红利再投资": "money_dividend"},
		"wealth":   {"申购": "wealth_buy", "购买": "wealth_buy", "买入": "wealth_buy", "赎回": "wealth_sell", "卖出": "wealth_sell", "收益": "wealth_dividend", "分红": "wealth_dividend", "红利再投": "wealth_dividend", "红利再投资": "wealth_dividend"},
	}
	if kind := family[source][value]; kind != "" {
		return kind, nil
	}
	return "", errors.New("无法识别交易类型：" + value + "；请修改类型列或明确使用默认类型")
}

func statementSubjectID(tx *sql.Tx, value, fallback string, kind int) (string, error) {
	if value == "" || value == "/" || value == "-" {
		if fallback != "" {
			return fallback, nil
		}
		return "", errors.New("缺少收支分类")
	}
	rows, e := queryTx(tx, "SELECT SubjectID FROM Subject WHERE isDeleted=0 AND SubjectType=? AND (SubjectID=? OR SubjectName=?)", kind, value, value)
	if e != nil {
		return "", e
	}
	if len(rows) == 1 {
		return fmt.Sprint(rows[0]["SubjectID"]), nil
	}
	if len(rows) == 0 && fallback != "" {
		return fallback, nil
	}
	return "", errors.New("无法唯一匹配此方向的收支分类：" + value)
}
