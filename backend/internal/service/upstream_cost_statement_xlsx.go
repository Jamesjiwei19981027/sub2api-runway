package service

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"github.com/xuri/excelize/v2"
)

const (
	maxStatementWorksheetRows = MaxUpstreamStatementRows + 1
	maxStatementColumns       = 128
	maxStatementUnzipBytes    = 256 << 20
)

// Only numeric XLSX cells are normalized. Text amounts retain the CSV parser's
// strict decimal rules. Bound exponent length before allocating a decimal.
var statementXLSXNumber = regexp.MustCompile(`^-?[0-9]{1,20}(\.[0-9]{1,20})?([eE][+-]?[0-9]{1,2})?$`)

// ParseUpstreamStatementXLSX shares CSV validation and matching. XLSX files are
// parsed on the server; formulas are never evaluated and matched fields must be
// literal values. No debit or wallet mutation occurs while reading a statement.
func ParseUpstreamStatementXLSX(content []byte, worksheet, timezone, currency string) (*UpstreamStatement, error) {
	if len(content) == 0 || len(content) > MaxUpstreamStatementBytes {
		return nil, fmt.Errorf("XLSX 不能为空且不能超过 32 MiB")
	}
	if currency != "USD" {
		return nil, fmt.Errorf("目前只支持最终已扣款的 USD 账单")
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return nil, fmt.Errorf("请选择有效的账单时区")
	}
	// Inspect archive sizes before the spreadsheet library expands any entries.
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil || len(archive.File) > 2048 {
		return nil, fmt.Errorf("无法读取 XLSX，请确认文件未损坏、未加密，且不是旧版 XLS")
	}
	var expanded uint64
	for _, entry := range archive.File {
		if entry.UncompressedSize64 > maxStatementUnzipBytes || expanded > maxStatementUnzipBytes-entry.UncompressedSize64 {
			return nil, fmt.Errorf("XLSX 解压后超过 256 MiB，请拆分账单文件")
		}
		expanded += entry.UncompressedSize64
	}
	book, err := excelize.OpenReader(bytes.NewReader(content), excelize.Options{
		RawCellValue: true, UnzipSizeLimit: maxStatementUnzipBytes, UnzipXMLSizeLimit: 8 << 20,
	})
	if book != nil {
		defer book.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("无法读取 XLSX，请确认文件未损坏、未加密，且不是旧版 XLS")
	}
	if len(book.GetSheetList()) == 0 || len(book.GetSheetList()) > 64 {
		return nil, fmt.Errorf("XLSX 工作表数量无效，最多支持 64 个工作表")
	}
	props, err := book.GetWorkbookProps()
	if err != nil {
		return nil, fmt.Errorf("无法读取 XLSX 日期设置")
	}
	date1904 := props.Date1904 != nil && *props.Date1904
	selected := worksheet
	if selected != "" {
		found := false
		for _, name := range book.GetSheetList() {
			found = found || name == selected
		}
		if !found {
			return nil, fmt.Errorf("找不到 XLSX 工作表 %q，可选：%s", selected, strings.Join(book.GetSheetList(), "、"))
		}
	} else {
		var candidates []string
		for _, name := range book.GetSheetList() {
			visible, visibleErr := book.GetSheetVisible(name)
			if visibleErr != nil {
				return nil, fmt.Errorf("无法读取 XLSX 工作表 %q 的显示状态", name)
			}
			if !visible {
				continue
			}
			header, _, headerErr := statementXLSXHeader(book, name)
			if headerErr != nil {
				return nil, headerErr
			}
			if isStatementXLSXHeader(header) {
				candidates = append(candidates, name)
			}
		}
		if len(candidates) == 0 {
			return nil, fmt.Errorf("未找到账单工作表：需 Time、Model、Billed Cost，以及 Request ID 或完整的四项 Token 表头")
		}
		if len(candidates) > 1 {
			return nil, fmt.Errorf("XLSX 有多个账单工作表，请填写本次要导入的工作表名称：%s", strings.Join(candidates, "、"))
		}
		selected = candidates[0]
	}
	if err := validateStatementXLSXDimension(book, selected); err != nil {
		return nil, err
	}
	text, lines, err := statementXLSXCSV(book, selected, date1904)
	if err != nil {
		return nil, err
	}
	stmt, err := ParseUpstreamStatement(text, timezone, currency)
	if err != nil {
		return nil, fmt.Errorf("XLSX 工作表 %q：%s", selected, err)
	}
	for i := range stmt.Rows {
		stmt.Rows[i].Line = lines[i]
	}
	// Include the selected worksheet: importing another page in the same file
	// must not be mistaken for a replay of the previous page.
	digest := sha256.New()
	digest.Write([]byte(currency + "\x00" + timezone + "\x00xlsx\x00" + selected + "\x00"))
	digest.Write(content)
	stmt.Digest = hex.EncodeToString(digest.Sum(nil))
	return stmt, nil
}

func validateStatementXLSXDimension(book *excelize.File, sheet string) error {
	dimension, err := book.GetSheetDimension(sheet)
	if err != nil {
		return fmt.Errorf("无法读取 XLSX 工作表 %q 的尺寸", sheet)
	}
	end := dimension
	if _, after, ok := strings.Cut(dimension, ":"); ok {
		end = after
	}
	column, row, err := excelize.CellNameToCoordinates(end)
	if err != nil {
		return fmt.Errorf("XLSX 工作表 %q 的数据范围无效", sheet)
	}
	if row > maxStatementWorksheetRows {
		return fmt.Errorf("XLSX 工作表最多 50000 条记录（另含表头和空行），请拆分账单")
	}
	if column > maxStatementColumns {
		return fmt.Errorf("XLSX 工作表超过 128 列，请删除无关列后重试")
	}
	return nil
}

func isStatementXLSXHeader(header []string) bool {
	columns := make(map[string]bool, len(header))
	for _, value := range header {
		columns[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(value, "\ufeff")))] = true
	}
	return columns["time"] && columns["model"] && columns["billed cost"] &&
		(columns["request id"] || (columns["input tokens"] && columns["output tokens"] && columns["cache read tokens"] && columns["cache creation tokens"]))
}

func statementXLSXHeader(book *excelize.File, sheet string) ([]string, int, error) {
	rows, err := book.Rows(sheet)
	if err != nil {
		return nil, 0, fmt.Errorf("无法读取 XLSX 工作表 %q", sheet)
	}
	defer rows.Close()
	for line := 1; rows.Next(); line++ {
		if line > maxStatementWorksheetRows {
			return nil, 0, fmt.Errorf("XLSX 工作表 %q 超过 50001 行，请删除空白行或拆分账单", sheet)
		}
		values, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, 0, fmt.Errorf("无法读取 XLSX 工作表 %q 的第 %d 行", sheet, line)
		}
		if statementRowEmpty(values) {
			continue
		}
		return values, line, nil
	}
	return nil, 0, rows.Error()
}

func statementRowEmpty(values []string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return false
		}
	}
	return true
}

func statementXLSXCSV(book *excelize.File, sheet string, date1904 bool) (string, []int, error) {
	header, headerLine, err := statementXLSXHeader(book, sheet)
	if err != nil {
		return "", nil, err
	}
	for len(header) > 0 && strings.TrimSpace(header[len(header)-1]) == "" {
		header = header[:len(header)-1]
	}
	for i := range header {
		header[i] = strings.TrimSpace(strings.TrimPrefix(header[i], "\ufeff"))
	}
	if len(header) == 0 || len(header) > maxStatementColumns {
		return "", nil, fmt.Errorf("XLSX 工作表 %q 表头无效或超过 128 列", sheet)
	}
	var output bytes.Buffer
	writer := csv.NewWriter(&output)
	if err := writer.Write(header); err != nil {
		return "", nil, err
	}
	rows, err := book.Rows(sheet)
	if err != nil {
		return "", nil, fmt.Errorf("无法读取 XLSX 工作表 %q", sheet)
	}
	defer rows.Close()
	var lines []int
	for line := 1; rows.Next(); line++ {
		if line > maxStatementWorksheetRows {
			return "", nil, fmt.Errorf("XLSX 工作表最多 50000 条记录（另含表头和空行），请拆分账单")
		}
		values, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return "", nil, fmt.Errorf("无法读取 XLSX 第 %d 行", line)
		}
		if line <= headerLine || statementRowEmpty(values) {
			continue
		}
		if len(values) > len(header) && !statementRowEmpty(values[len(header):]) {
			return "", nil, fmt.Errorf("XLSX 第 %d 行存在没有表头的非空列", line)
		}
		record := make([]string, len(header))
		copy(record, values)
		for col, name := range header {
			key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(name, "\ufeff")))
			if key != "time" && key != "model" && key != "request id" && key != "billed cost" && key != "currency" &&
				key != "input tokens" && key != "output tokens" && key != "cache read tokens" && key != "cache creation tokens" {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(col+1, line)
			formula, formulaErr := book.GetCellFormula(sheet, cell)
			kind, kindErr := book.GetCellType(sheet, cell)
			if formulaErr != nil || kindErr != nil {
				return "", nil, fmt.Errorf("无法读取 XLSX 单元格 %s", cell)
			}
			if formula != "" || kind == excelize.CellTypeFormula || kind == excelize.CellTypeError || kind == excelize.CellTypeBool {
				return "", nil, fmt.Errorf("XLSX 单元格 %s 必须是实际值，不能是公式、错误值或布尔值", cell)
			}
			if kind != excelize.CellTypeNumber && kind != excelize.CellTypeUnset {
				continue
			}
			raw := strings.TrimSpace(record[col])
			if raw == "" {
				continue
			}
			if key == "time" {
				record[col], err = statementXLSXDate(raw, date1904)
				if err != nil {
					return "", nil, fmt.Errorf("XLSX 单元格 %s 日期无效", cell)
				}
			} else if key == "billed cost" || strings.HasSuffix(key, " tokens") {
				if !statementXLSXNumber.MatchString(raw) {
					return "", nil, fmt.Errorf("XLSX 单元格 %s 数字无效", cell)
				}
				number, parseErr := decimal.NewFromString(raw)
				if parseErr != nil {
					return "", nil, fmt.Errorf("XLSX 单元格 %s 数字无效", cell)
				}
				record[col] = number.String()
			}
		}
		if err := writer.Write(record); err != nil {
			return "", nil, err
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			return "", nil, err
		}
		if output.Len() > MaxUpstreamStatementBytes {
			return "", nil, fmt.Errorf("XLSX 转换后超过 32 MiB，请拆分账单")
		}
		lines = append(lines, line)
	}
	if err := rows.Error(); err != nil {
		return "", nil, fmt.Errorf("XLSX 工作表 %q 读取不完整", sheet)
	}
	writer.Flush()
	return output.String(), lines, writer.Error()
}

func statementXLSXDate(raw string, date1904 bool) (string, error) {
	serial, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(serial) || math.IsInf(serial, 0) || serial < 0 || serial >= 2958466 || (!date1904 && int(serial) == 60) {
		return "", fmt.Errorf("invalid Excel date")
	}
	days := math.Floor(serial)
	date, err := excelize.ExcelDateToTime(days, date1904)
	if err != nil {
		return "", err
	}
	date = date.Add(time.Duration(math.Round((serial-days)*86400*1e6)) * time.Microsecond)
	if date.Year() < 1900 || date.Year() > 9999 {
		return "", fmt.Errorf("invalid Excel date")
	}
	// Excel serial dates are wall times in the administrator-selected timezone.
	return date.Format("2006-01-02 15:04:05.999999"), nil
}
