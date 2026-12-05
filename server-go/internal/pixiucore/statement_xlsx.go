package pixiucore

// Read bounded OOXML parts without extracting files or evaluating formulas.
import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const xlsxMaxFile = 8 << 20
const xlsxMaxPart = 32 << 20
const xlsxMaxRows = 10020
const xlsxMaxColumns = 256
const xlsxMaxCells = 500000

type xlsxPackage map[string]*zip.File

func (p xlsxPackage) part(name string) ([]byte, error) {
	f := p[name]
	if f == nil {
		return nil, fmt.Errorf("Excel 缺少组成文件：%s", name)
	}
	if f.UncompressedSize64 > xlsxMaxPart {
		return nil, errors.New("Excel 组成文件解压后超过 32 MB")
	}
	r, e := f.Open()
	if e != nil {
		return nil, errors.New("Excel 压缩内容无法读取")
	}
	defer r.Close()
	b, e := io.ReadAll(io.LimitReader(r, xlsxMaxPart+1))
	if e != nil || len(b) > xlsxMaxPart {
		return nil, errors.New("Excel 组成文件损坏或过大")
	}
	return b, nil
}
func (p xlsxPackage) decode(name string, v any) error {
	b, e := p.part(name)
	if e != nil {
		return e
	}
	if e = xml.Unmarshal(b, v); e != nil {
		return fmt.Errorf("Excel XML 无法解析：%s", name)
	}
	return nil
}

type xlsxRelationship struct {
	ID     string `xml:"Id,attr"`
	Type   string `xml:"Type,attr"`
	Target string `xml:"Target,attr"`
	Mode   string `xml:"TargetMode,attr"`
}
type xlsxText struct {
	Text string `xml:"t"`
	Runs []struct {
		Text string `xml:"t"`
	} `xml:"r"`
}

func (v xlsxText) value() (string, error) {
	var b strings.Builder
	b.WriteString(v.Text)
	for _, r := range v.Runs {
		b.WriteString(r.Text)
	}
	if b.Len() > 65536 {
		return "", errors.New("单元格文本超过 64 KB")
	}
	return b.String(), nil
}

type xlsxCell struct {
	Ref     string    `xml:"r,attr"`
	Type    string    `xml:"t,attr"`
	Style   int       `xml:"s,attr"`
	Value   *string   `xml:"v"`
	Inline  xlsxText  `xml:"is"`
	Formula *struct{} `xml:"f"`
}
type xlsxRow struct {
	Number int        `xml:"r,attr"`
	Cells  []xlsxCell `xml:"c"`
}

func xlsxDecodeRow(d *xml.Decoder, start xml.StartElement) (xlsxRow, error) {
	var row xlsxRow
	for _, attr := range start.Attr {
		if attr.Name.Local == "r" {
			n, e := strconv.Atoi(attr.Value)
			if e != nil || n < 1 {
				return row, errors.New("记录行号无效")
			}
			row.Number = n
		}
	}
	for {
		token, e := d.Token()
		if e != nil {
			return row, e
		}
		switch token := token.(type) {
		case xml.EndElement:
			if token.Name == start.Name {
				return row, nil
			}
		case xml.StartElement:
			if token.Name.Local != "c" {
				if e = d.Skip(); e != nil {
					return row, e
				}
				continue
			}
			if len(row.Cells) >= xlsxMaxColumns {
				return row, errors.New("每行最多 256 个单元格")
			}
			var cell xlsxCell
			if e = d.DecodeElement(&cell, &token); e != nil {
				return row, e
			}
			row.Cells = append(row.Cells, cell)
		}
	}
}

type xlsxFormat struct {
	ID   int    `xml:"numFmtId,attr"`
	Code string `xml:"formatCode,attr"`
}
type xlsxStyle struct {
	ID int `xml:"numFmtId,attr"`
}
type xlsxStyleInfo struct {
	format      string
	date, clock bool
}

func readXLSXStatement(encoded, sheet string) (statementData, error) {
	var out statementData
	if len(encoded) > base64.StdEncoding.EncodedLen(xlsxMaxFile) {
		return out, errors.New("Excel 文件超过 8 MB")
	}
	b, e := base64.StdEncoding.Strict().DecodeString(encoded)
	if e != nil || len(b) == 0 || len(b) > xlsxMaxFile {
		return out, errors.New("Excel 内容无效或超过 8 MB")
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		return out, errors.New("文件不是可读取的 .xlsx；旧 .xls、加密文件请另存为 .xlsx 或 CSV")
	}
	if len(z.File) > 1024 {
		return out, errors.New("Excel 组成文件过多")
	}
	p := xlsxPackage{}
	var total uint64
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		if path.Clean(f.Name) != f.Name || strings.HasPrefix(f.Name, "/") || strings.HasPrefix(f.Name, "../") || strings.Contains(f.Name, "\\") {
			return out, errors.New("Excel 压缩路径无效")
		}
		if _, ok := p[f.Name]; ok {
			return out, errors.New("Excel 含重复组成文件")
		}
		if f.Flags&1 != 0 {
			return out, errors.New("不支持加密 Excel 文件")
		}
		if f.UncompressedSize64 > xlsxMaxPart {
			return out, errors.New("Excel 组成文件解压后超过 32 MB")
		}
		total += f.UncompressedSize64
		if total > 64<<20 {
			return out, errors.New("Excel 解压内容超过 64 MB")
		}
		if strings.Contains(strings.ToLower(f.Name), "vbaproject") {
			return out, errors.New("请将含宏文件另存为不含宏的 .xlsx")
		}
		p[f.Name] = f
	}
	var types struct {
		Overrides []struct {
			Name string `xml:"PartName,attr"`
			Type string `xml:"ContentType,attr"`
		} `xml:"Override"`
	}
	if e = p.decode("[Content_Types].xml", &types); e != nil {
		return out, e
	}
	mainOK := false
	for _, t := range types.Overrides {
		if strings.Contains(strings.ToLower(t.Type), "macroenabled") {
			return out, errors.New("不支持含宏 Excel 文件")
		}
		if t.Name == "/xl/workbook.xml" && t.Type == "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml" {
			mainOK = true
		}
	}
	if !mainOK {
		return out, errors.New("文件不是标准 .xlsx 工作簿")
	}
	var book struct {
		DateSystem struct {
			Date1904 string `xml:"date1904,attr"`
		} `xml:"workbookPr"`
		Sheets []struct {
			Name  string `xml:"name,attr"`
			Rel   string `xml:"id,attr"`
			State string `xml:"state,attr"`
		} `xml:"sheets>sheet"`
	}
	if e = p.decode("xl/workbook.xml", &book); e != nil {
		return out, e
	}
	if len(book.Sheets) == 0 || len(book.Sheets) > 100 {
		return out, errors.New("Excel 工作表数量须为 1–100")
	}
	var rels struct {
		Items []xlsxRelationship `xml:"Relationship"`
	}
	if e = p.decode("xl/_rels/workbook.xml.rels", &rels); e != nil {
		return out, e
	}
	targets, relTypes := map[string]string{}, map[string]string{}
	sharedPath, stylePath := "", ""
	for _, rel := range rels.Items {
		if rel.Mode == "External" {
			continue
		}
		target := rel.Target
		if strings.ContainsAny(target, "\\:#?") {
			return out, errors.New("Excel 关系路径无效")
		}
		if strings.HasPrefix(target, "/") {
			target = strings.TrimPrefix(target, "/")
		} else {
			target = path.Join("xl", target)
		}
		if path.Clean(target) != target || strings.HasPrefix(target, "../") {
			return out, errors.New("Excel 关系路径无效")
		}
		if _, ok := targets[rel.ID]; ok {
			return out, errors.New("Excel 含重复关系标识")
		}
		targets[rel.ID], relTypes[rel.ID] = target, rel.Type
		if strings.HasSuffix(rel.Type, "/sharedStrings") {
			sharedPath = target
		}
		if strings.HasSuffix(rel.Type, "/styles") {
			stylePath = target
		}
	}
	selected := ""
	names := map[string]bool{}
	for _, s := range book.Sheets {
		if s.Name == "" || names[s.Name] {
			return out, errors.New("Excel 工作表名称为空或重复")
		}
		names[s.Name] = true
		if !strings.HasSuffix(relTypes[s.Rel], "/worksheet") {
			continue
		}
		hidden := s.State == "hidden" || s.State == "veryHidden"
		out.sheets = append(out.sheets, StatementSheet{Name: s.Name, Hidden: hidden})
		if sheet == s.Name || sheet == "" && selected == "" && !hidden {
			selected = targets[s.Rel]
			out.sheet = s.Name
		}
	}
	if selected == "" {
		return out, errors.New("所选工作表不存在或没有可见工作表")
	}
	shared := []string{}
	if sharedPath != "" {
		raw, e := p.part(sharedPath)
		if e != nil {
			return out, e
		}
		d := xml.NewDecoder(bytes.NewReader(raw))
		for {
			tok, e := d.Token()
			if e == io.EOF {
				break
			}
			if e != nil {
				return out, errors.New("Excel 共享文本损坏")
			}
			if s, ok := tok.(xml.StartElement); ok && s.Name.Local == "si" {
				var v xlsxText
				if e = d.DecodeElement(&v, &s); e != nil {
					return out, errors.New("Excel 共享文本无效")
				}
				text, e := v.value()
				if e != nil {
					return out, e
				}
				shared = append(shared, text)
				if len(shared) > xlsxMaxCells {
					return out, errors.New("Excel 共享文本超过 500000 项")
				}
			}
		}
	}
	styles := []xlsxStyleInfo{{}}
	if stylePath != "" {
		var raw struct {
			Formats []xlsxFormat `xml:"numFmts>numFmt"`
			Styles  []xlsxStyle  `xml:"cellXfs>xf"`
		}
		if e = p.decode(stylePath, &raw); e != nil {
			return out, e
		}
		formats := map[int]string{}
		for _, f := range raw.Formats {
			formats[f.ID] = f.Code
		}
		if len(raw.Styles) > 10000 {
			return out, errors.New("Excel 样式过多")
		}
		if len(raw.Styles) > 0 {
			styles = nil
			for _, s := range raw.Styles {
				styles = append(styles, xlsxNumberStyle(s.ID, formats[s.ID]))
			}
		}
	}
	raw, e := p.part(selected)
	if e != nil {
		return out, e
	}
	d := xml.NewDecoder(bytes.NewReader(raw))
	lastRow, cells := 0, 0
	inData, seenData := false, false
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return out, errors.New("Excel 工作表 XML 损坏")
		}
		if end, ok := tok.(xml.EndElement); ok && end.Name.Local == "sheetData" {
			inData = false
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local == "sheetData" {
			if seenData {
				return out, errors.New("Excel 重复的数据区域")
			}
			inData = true
			seenData = true
		}
		if start.Name.Local != "row" || !inData {
			continue
		}
		row, e := xlsxDecodeRow(d, start)
		if e != nil {
			return out, fmt.Errorf("Excel 记录行无法解析：%w", e)
		}
		if row.Number == 0 {
			row.Number = lastRow + 1
		}
		if row.Number <= lastRow || row.Number > 1048576 {
			return out, errors.New("Excel 记录行号无效")
		}
		lastRow = row.Number
		values := []string{}
		lastCol := 0
		hasContent := false
		for _, c := range row.Cells {
			cells++
			if cells > xlsxMaxCells {
				return out, errors.New("Excel 工作表单元格超过 500000 个")
			}
			col := lastCol + 1
			if c.Ref != "" {
				var rowID int
				col, rowID, e = xlsxCellPosition(c.Ref)
				if e != nil || rowID != row.Number {
					return out, errors.New("Excel 单元格位置无效")
				}
			}
			if col <= lastCol || col > xlsxMaxColumns {
				return out, errors.New("Excel 列顺序无效或超过 256 列")
			}
			lastCol = col
			if c.Style < 0 || c.Style >= len(styles) {
				return out, fmt.Errorf("Excel 第 %d 行样式不存在", row.Number)
			}
			value, e := xlsxCellValue(c, shared, styles[c.Style], book.DateSystem.Date1904 == "1" || book.DateSystem.Date1904 == "true")
			if e != nil {
				return out, fmt.Errorf("Excel 第 %d 行第 %d 列：%w", row.Number, col, e)
			}
			for len(values) < col {
				values = append(values, "")
			}
			values[col-1] = value
			if strings.TrimSpace(value) != "" {
				hasContent = true
			}
		}
		if !hasContent {
			continue
		}
		if row.Number > xlsxMaxRows {
			return out, errors.New("Excel 最多 10000 行数据及 20 行说明，请删除远处多余内容")
		}
		for len(out.records) < row.Number {
			out.records = append(out.records, []string{})
		}
		out.records[row.Number-1] = values
	}
	if !seenData {
		return out, errors.New("所选内容不是工作表数据")
	}
	return out, nil
}
func xlsxCellPosition(ref string) (int, int, error) {
	col, i := 0, 0
	for i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z' {
		col = col*26 + int(ref[i]-'A'+1)
		i++
		if col > xlsxMaxColumns {
			return 0, 0, errors.New("列超限")
		}
	}
	if i == 0 || i == len(ref) {
		return 0, 0, errors.New("位置无效")
	}
	row, e := strconv.Atoi(ref[i:])
	if e != nil || row < 1 || row > 1048576 {
		return 0, 0, errors.New("行无效")
	}
	return col, row, nil
}

var xlsxNumeric = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]{1,3})?$`)
var xlsxZeros = regexp.MustCompile(`^0{1,64}$`)

func xlsxDecimal(raw string) (string, error) {
	if len(raw) > 256 || !xlsxNumeric.MatchString(raw) {
		return "", errors.New("数字格式无效")
	}
	sign := ""
	if raw[0] == '-' || raw[0] == '+' {
		if raw[0] == '-' {
			sign = "-"
		}
		raw = raw[1:]
	}
	exponent := 0
	if i := strings.IndexAny(raw, "eE"); i >= 0 {
		exponent, _ = strconv.Atoi(raw[i+1:])
		raw = raw[:i]
	}
	point := strings.IndexByte(raw, '.')
	if point < 0 {
		point = len(raw)
	}
	digits := strings.ReplaceAll(raw, ".", "")
	point += exponent
	if point <= 0 {
		raw = "0." + strings.Repeat("0", -point) + digits
	} else if point >= len(digits) {
		raw = digits + strings.Repeat("0", point-len(digits))
	} else {
		raw = digits[:point] + "." + digits[point:]
	}
	if strings.Contains(raw, ".") {
		raw = strings.TrimRight(strings.TrimRight(raw, "0"), ".")
	}
	raw = strings.TrimLeft(raw, "0")
	if raw == "" {
		raw = "0"
	}
	if raw[0] == '.' {
		raw = "0" + raw
	}
	if raw == "0" {
		sign = ""
	}
	return sign + raw, nil
}
func xlsxNumberStyle(id int, format string) xlsxStyleInfo {
	out := xlsxStyleInfo{format: format}
	switch {
	case id >= 14 && id <= 17 || id >= 27 && id <= 36 || id >= 50 && id <= 58:
		out.date = true
		return out
	case id >= 18 && id <= 21 || id >= 45 && id <= 47:
		out.clock = true
		return out
	case id == 22:
		out.date = true
		out.clock = true
		return out
	}
	var clean strings.Builder
	quoted, bracket := false, false
	for i := 0; i < len(format); i++ {
		ch := format[i]
		if ch == '"' {
			quoted = !quoted
			continue
		}
		if quoted {
			continue
		}
		if ch == '\\' || ch == '_' || ch == '*' {
			i++
			continue
		}
		if ch == '[' {
			bracket = true
			continue
		}
		if ch == ']' {
			bracket = false
			continue
		}
		if bracket {
			continue
		}
		if ch == ';' {
			break
		}
		clean.WriteByte(ch)
	}
	code := strings.ToLower(clean.String())
	out.date = strings.ContainsAny(code, "yd")
	out.clock = strings.ContainsAny(code, "hs")
	return out
}
func xlsxCellValue(c xlsxCell, shared []string, style xlsxStyleInfo, date1904 bool) (string, error) {
	if c.Formula != nil {
		return "", errors.New("含公式，请在 Excel 中复制并粘贴为值后导入")
	}
	raw := ""
	if c.Value != nil {
		raw = *c.Value
	}
	switch c.Type {
	case "s":
		i, e := strconv.Atoi(raw)
		if e != nil || i < 0 || i >= len(shared) {
			return "", errors.New("共享文本索引无效")
		}
		return shared[i], nil
	case "inlineStr":
		return c.Inline.value()
	case "str":
		if len(raw) > 65536 {
			return "", errors.New("文本超过 64 KB")
		}
		return raw, nil
	case "d":
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
			if t, e := time.Parse(layout, raw); e == nil {
				return t.Format("2006-01-02 15:04:05"), nil
			}
		}
		return "", errors.New("ISO 日期无效")
	case "e":
		return "", errors.New("含 Excel 错误值 " + raw)
	case "b":
		if raw == "1" {
			return "是", nil
		}
		if raw == "0" {
			return "否", nil
		}
		return "", errors.New("布尔值无效")
	case "", "n":
		if raw == "" {
			return "", nil
		}
		value, e := xlsxDecimal(raw)
		if e != nil {
			return "", e
		}
		if style.date || style.clock {
			return xlsxDate(value, style, date1904)
		}
		if xlsxZeros.MatchString(style.format) && !strings.ContainsAny(value, ".-") && len(value) < len(style.format) {
			value = strings.Repeat("0", len(style.format)-len(value)) + value
		}
		return value, nil
	default:
		return "", errors.New("不支持的单元格类型")
	}
}
func xlsxDate(raw string, style xlsxStyleInfo, date1904 bool) (string, error) {
	serial, e := strconv.ParseFloat(raw, 64)
	if e != nil || math.IsNaN(serial) || math.IsInf(serial, 0) || serial < 0 || serial > 2958465 {
		return "", errors.New("Excel 日期超出支持范围")
	}
	days := int(math.Floor(serial))
	seconds := int(math.Round((serial - float64(days)) * 86400))
	if seconds == 86400 {
		days++
		seconds = 0
	}
	if !style.date {
		if days != 0 {
			return "", errors.New("不支持超过 24 小时的时长，请转换为交易时间")
		}
		return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60), nil
	}
	base := time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC)
	if date1904 {
		base = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	} else {
		if days == 60 {
			return "", errors.New("Excel 虚构的 1900-02-29 不是有效日期")
		}
		if days > 60 {
			days--
		}
	}
	date := base.AddDate(0, 0, days).Add(time.Duration(seconds) * time.Second)
	if date.Year() > 9999 {
		return "", errors.New("日期超过 9999 年")
	}
	if style.clock {
		return date.Format("2006-01-02 15:04:05"), nil
	}
	return date.Format("2006-01-02"), nil
}
