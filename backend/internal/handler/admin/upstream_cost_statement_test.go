package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

type statementHandlerRepository struct {
	service.UsageLogRepository
	statement *service.UpstreamStatement
}

func (r *statementHandlerRepository) ReconcileUpstreamStatement(_ context.Context, accountID, _ int64, stmt *service.UpstreamStatement, _ string, _ bool) (*service.UpstreamCostStatementResult, error) {
	r.statement = stmt
	return &service.UpstreamCostStatementResult{AccountID: accountID, Matched: len(stmt.Rows)}, nil
}

func (*statementHandlerRepository) AccountCostSources(context.Context, []int64) (map[int64]string, error) {
	return nil, nil
}

func TestReconcileUpstreamStatementCSVAndXLSX(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	header := []any{"Time", "Model", "Request ID", "Billed Cost"}
	record := []any{"2026-12-20 11:17:23", "model", "up-1", "0.13702320"}
	require.NoError(t, book.SetSheetRow("Sheet1", "A1", &header))
	require.NoError(t, book.SetSheetRow("Sheet1", "A2", &record))
	xlsx, err := book.WriteToBuffer()
	require.NoError(t, err)
	csv := "Time,Model,Request ID,Billed Cost\n2026-12-20 11:17:23,model,up-1,0.13702320\n"
	for _, tt := range []struct {
		name, csv string
		xlsx      []byte
		wantCode  int
	}{
		{name: "CSV compatibility", csv: csv, wantCode: 200},
		{name: "XLSX upload", xlsx: xlsx.Bytes(), wantCode: 200},
		{name: "reject both formats", csv: csv, xlsx: xlsx.Bytes(), wantCode: 400},
		{name: "reject corrupt XLSX", xlsx: []byte("bad"), wantCode: 400},
		{name: "reject empty", wantCode: 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &statementHandlerRepository{}
			handler := NewDashboardHandler(service.NewDashboardService(repo, nil, nil, nil), nil)
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.POST("/statement", func(c *gin.Context) {
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
				handler.ReconcileUpstreamStatement(c)
			})
			payload, err := json.Marshal(map[string]any{"account_id": 14, "csv": tt.csv, "xlsx": tt.xlsx, "timezone": "Asia/Shanghai", "currency": "USD", "apply": false})
			require.NoError(t, err)
			request := httptest.NewRequest(http.MethodPost, "/statement", bytes.NewReader(payload))
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			require.Equal(t, tt.wantCode, recorder.Code, recorder.Body.String())
			if tt.wantCode == http.StatusOK {
				require.NotNil(t, repo.statement)
				require.Equal(t, "0.13702320", repo.statement.Rows[0].Cost)
			} else {
				require.Nil(t, repo.statement)
			}
		})
	}
}
