//go:build unit

package service

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestUpstreamStatementXLSXNumericValuesAndSafetyLimits(t *testing.T) {
	for _, tt := range []struct {
		name, wantError string
		value           any
	}{
		{name: "small numeric amount", value: 0.00000001},
		{name: "negative", value: -0.1, wantError: "Billed Cost"},
		{name: "too many decimals", value: 0.123456789, wantError: "Billed Cost"},
		{name: "text exponent stays invalid", value: "1e-8", wantError: "Billed Cost"},
		{name: "boolean", value: true, wantError: "布尔值"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			book := excelize.NewFile()
			defer book.Close()
			for i, row := range [][]any{{"Time", "Model", "Request ID", "Billed Cost"}, {"2026-12-20T11:17:23+08:00", "model", "id", tt.value}} {
				cell, err := excelize.CoordinatesToCellName(1, i+1)
				require.NoError(t, err)
				require.NoError(t, book.SetSheetRow("Sheet1", cell, &row))
			}
			buffer, err := book.WriteToBuffer()
			require.NoError(t, err)
			stmt, err := ParseUpstreamStatementXLSX(buffer.Bytes(), "", "UTC", "USD")
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "0.00000001", stmt.Rows[0].Cost)
			require.Equal(t, "2026-12-20T03:17:23Z", stmt.Rows[0].Time.UTC().Format(time.RFC3339))
			_, err = ParseUpstreamStatementXLSX(buffer.Bytes(), "", "UTC", "CNY")
			require.ErrorContains(t, err, "USD")
			require.NoError(t, book.SetCellValue("Sheet1", "A50002", "must not be silently truncated"))
			buffer, err = book.WriteToBuffer()
			require.NoError(t, err)
			_, err = ParseUpstreamStatementXLSX(buffer.Bytes(), "", "UTC", "USD")
			require.ErrorContains(t, err, "50000")
		})
	}
	_, err := ParseUpstreamStatementXLSX([]byte(strings.Repeat("x", MaxUpstreamStatementBytes+1)), "", "UTC", "USD")
	require.ErrorContains(t, err, "32 MiB")
}

func TestUpstreamStatementCSVRowLimit(t *testing.T) {
	row := "2026-12-20 11:17:23,model,upstream-id,0.01\n"
	content := "Time,Model,Request ID,Billed Cost\n" + strings.Repeat(row, MaxUpstreamStatementRows)
	stmt, err := ParseUpstreamStatement(content, "UTC", "USD")
	require.NoError(t, err)
	require.Len(t, stmt.Rows, MaxUpstreamStatementRows)
	content += row
	_, err = ParseUpstreamStatement(content, "UTC", "USD")
	require.ErrorContains(t, err, "最多导入 50000 行")
}

func TestUpstreamStatementXLSX1904DatesAndOriginalRowNumbers(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	date1904 := true
	require.NoError(t, book.SetWorkbookProps(&excelize.WorkbookPropsOptions{Date1904: &date1904}))
	header := []any{"Time", "Model", "Request ID", "Billed Cost"}
	record := []any{time.Date(2026, 12, 20, 11, 17, 23, 0, time.UTC), "model", "id", "0.13702320"}
	require.NoError(t, book.SetSheetRow("Sheet1", "A2", &header))
	require.NoError(t, book.SetSheetRow("Sheet1", "A4", &record))
	buffer, err := book.WriteToBuffer()
	require.NoError(t, err)
	stmt, err := ParseUpstreamStatementXLSX(buffer.Bytes(), "", "Asia/Shanghai", "USD")
	require.NoError(t, err)
	require.Equal(t, 4, stmt.Rows[0].Line)
	require.Equal(t, "2026-12-20T03:17:23Z", stmt.Rows[0].Time.UTC().Format(time.RFC3339))
	again, err := ParseUpstreamStatementXLSX(buffer.Bytes(), "Sheet1", "Asia/Shanghai", "USD")
	require.NoError(t, err)
	require.Equal(t, stmt.Digest, again.Digest)
	result, err := MatchUpstreamStatement(14, stmt, []UpstreamCostCandidate{{
		ID: 1, Model: "model", RequestID: "id", Time: stmt.Start, Cost: "0.3", Paid: "0.4", Source: "estimate",
	}})
	require.NoError(t, err)
	require.Equal(t, 1, result.Matched)
	require.Equal(t, "0.13702320", result.After)
	require.Equal(t, "0.26297680", result.Profit)
}
