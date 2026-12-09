//go:build unit

package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type stubHandlerRedeemRepo struct {
	codes map[int64]*service.RedeemCode
}

func (r *stubHandlerRedeemRepo) Create(context.Context, *service.RedeemCode) error        { return nil }
func (r *stubHandlerRedeemRepo) CreateBatch(context.Context, []service.RedeemCode) error { return nil }
func (r *stubHandlerRedeemRepo) Delete(context.Context, int64) error                     { return nil }
func (r *stubHandlerRedeemRepo) Use(context.Context, int64, int64) error                 { return nil }
func (r *stubHandlerRedeemRepo) List(context.Context, pagination.PaginationParams) ([]service.RedeemCode, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *stubHandlerRedeemRepo) ListWithFilters(context.Context, pagination.PaginationParams, string, string, string) ([]service.RedeemCode, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *stubHandlerRedeemRepo) ListByUser(context.Context, int64, int) ([]service.RedeemCode, error) {
	return nil, nil
}
func (r *stubHandlerRedeemRepo) ListByUserPaginated(context.Context, int64, pagination.PaginationParams, string) ([]service.RedeemCode, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *stubHandlerRedeemRepo) SumPositiveBalanceByUser(context.Context, int64) (float64, error) {
	return 0, nil
}
func (r *stubHandlerRedeemRepo) BatchUpdate(context.Context, []int64, service.RedeemCodeBatchUpdateFields) (int64, error) {
	return 0, nil
}
func (r *stubHandlerRedeemRepo) GetByID(_ context.Context, id int64) (*service.RedeemCode, error) {
	rc, ok := r.codes[id]
	if !ok {
		return nil, service.ErrRedeemCodeNotFound
	}
	cp := *rc
	return &cp, nil
}
func (r *stubHandlerRedeemRepo) GetByCode(_ context.Context, code string) (*service.RedeemCode, error) {
	for _, rc := range r.codes {
		if rc.Code == code {
			cp := *rc
			return &cp, nil
		}
	}
	return nil, service.ErrRedeemCodeNotFound
}
func (r *stubHandlerRedeemRepo) Update(_ context.Context, code *service.RedeemCode) error {
	cp := *code
	r.codes[code.ID] = &cp
	return nil
}

func TestRedeemHandlerBindLiandongOrderNo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ownerID := int64(7)
	repo := &stubHandlerRedeemRepo{
		codes: map[int64]*service.RedeemCode{
			15: {
				ID:     15,
				Code:   "CARD-2026-001",
				Type:   service.RedeemTypeBalance,
				Value:  100,
				Status: service.StatusUsed,
				UsedBy: &ownerID,
			},
		},
	}
	svc := service.NewRedeemService(repo, nil, nil, nil, nil, nil, nil, nil)
	h := NewRedeemHandler(svc)

	router := gin.New()
	router.PUT("/api/v1/redeem/history/:id/order-no", func(c *gin.Context) {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: ownerID})
		h.BindLiandongOrderNo(c)
	})

	body := bytes.NewBufferString(`{"liandong_order_no":"LD20261209888"}`)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/redeem/history/15/order-no", body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			ID              int64  `json:"id"`
			LiandongOrderNo string `json:"liandong_order_no"`
			Notes           *string `json:"notes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if resp.Data.LiandongOrderNo != "LD20261209888" {
		t.Fatalf("expected LD20261209888, got %q", resp.Data.LiandongOrderNo)
	}
	// 普通用户 balance 记录不应直接泄露内部 notes 文本
	if resp.Data.Notes != nil {
		t.Fatalf("expected notes to remain hidden for user balance code, got %v", *resp.Data.Notes)
	}
}
