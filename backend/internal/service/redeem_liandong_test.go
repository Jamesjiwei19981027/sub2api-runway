//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

type stubLiandongRedeemRepo struct {
	codes map[int64]*RedeemCode
}

func (r *stubLiandongRedeemRepo) Create(context.Context, *RedeemCode) error          { return nil }
func (r *stubLiandongRedeemRepo) CreateBatch(context.Context, []RedeemCode) error   { return nil }
func (r *stubLiandongRedeemRepo) Delete(context.Context, int64) error               { return nil }
func (r *stubLiandongRedeemRepo) Use(context.Context, int64, int64) error           { return nil }
func (r *stubLiandongRedeemRepo) List(context.Context, pagination.PaginationParams) ([]RedeemCode, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *stubLiandongRedeemRepo) ListWithFilters(context.Context, pagination.PaginationParams, string, string, string) ([]RedeemCode, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *stubLiandongRedeemRepo) ListByUser(context.Context, int64, int) ([]RedeemCode, error) {
	return nil, nil
}
func (r *stubLiandongRedeemRepo) ListByUserPaginated(context.Context, int64, pagination.PaginationParams, string) ([]RedeemCode, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *stubLiandongRedeemRepo) SumPositiveBalanceByUser(context.Context, int64) (float64, error) {
	return 0, nil
}
func (r *stubLiandongRedeemRepo) BatchUpdate(context.Context, []int64, RedeemCodeBatchUpdateFields) (int64, error) {
	return 0, nil
}
func (r *stubLiandongRedeemRepo) GetByID(_ context.Context, id int64) (*RedeemCode, error) {
	rc, ok := r.codes[id]
	if !ok {
		return nil, ErrRedeemCodeNotFound
	}
	cp := *rc
	return &cp, nil
}
func (r *stubLiandongRedeemRepo) GetByCode(_ context.Context, code string) (*RedeemCode, error) {
	for _, rc := range r.codes {
		if rc.Code == code {
			cp := *rc
			return &cp, nil
		}
	}
	return nil, ErrRedeemCodeNotFound
}
func (r *stubLiandongRedeemRepo) Update(_ context.Context, code *RedeemCode) error {
	cp := *code
	r.codes[code.ID] = &cp
	return nil
}

func TestNormalizeAndExtractLiandongOrderNo(t *testing.T) {
	got, err := NormalizeLiandongOrderNo("  LD20261209_8899-1  ")
	if err != nil || got != "LD20261209_8899-1" {
		t.Fatalf("unexpected normalize result: got=%q err=%v", got, err)
	}
	if empty, err := NormalizeLiandongOrderNo("   "); err != nil || empty != "" {
		t.Fatalf("empty order no should be allowed, got=%q err=%v", empty, err)
	}
	for _, bad := range []string{"123", "LD 2026", "订单12345", "LD<script>123"} {
		if _, err := NormalizeLiandongOrderNo(bad); err == nil {
			t.Fatalf("expected error for invalid order no %q", bad)
		}
	}

	notes := UpsertLiandongOrderNoInNotes("批次A", "LD20261209001")
	if notes != "批次A [LD:LD20261209001]" {
		t.Fatalf("unexpected notes: %q", notes)
	}
	if extracted := ExtractLiandongOrderNo(notes); extracted != "LD20261209001" {
		t.Fatalf("unexpected extracted: %q", extracted)
	}
	// 更新替换不重复追加
	updated := UpsertLiandongOrderNoInNotes(notes, "LD20261209999")
	if updated != "批次A [LD:LD20261209999]" {
		t.Fatalf("unexpected updated notes: %q", updated)
	}
	// 清空还原原备注
	cleared := UpsertLiandongOrderNoInNotes(updated, "")
	if cleared != "批次A" {
		t.Fatalf("unexpected cleared notes: %q", cleared)
	}
	// 兼容管理员手工备注格式
	if extracted := ExtractLiandongOrderNo("链动订单号：2026120988776655"); extracted != "2026120988776655" {
		t.Fatalf("expected loose chinese pattern match, got %q", extracted)
	}
}

func TestBindLiandongOrderNoAuthAndValidation(t *testing.T) {
	ownerID := int64(42)
	otherID := int64(99)
	repo := &stubLiandongRedeemRepo{
		codes: map[int64]*RedeemCode{
			1: {ID: 1, Code: "ABCD-1234", Type: RedeemTypeBalance, Value: 50, Status: StatusUsed, UsedBy: &ownerID, Notes: "活动批次"},
			2: {ID: 2, Code: "ADMIN-ADJ", Type: AdjustmentTypeAdminBalance, Value: 10, Status: StatusUsed, UsedBy: &ownerID},
			3: {ID: 3, Code: "UNUSED-1", Type: RedeemTypeBalance, Value: 20, Status: StatusUnused},
		},
	}
	svc := &RedeemService{redeemRepo: repo}

	// 本人绑定成功并保留原有备注
	rc, err := svc.BindLiandongOrderNo(context.Background(), ownerID, 1, "LD20261209001")
	if err != nil {
		t.Fatalf("bind failed: %v", err)
	}
	if ExtractLiandongOrderNo(rc.Notes) != "LD20261209001" {
		t.Fatalf("expected extracted order no, got notes=%q", rc.Notes)
	}
	if rc.Notes != "活动批次 [LD:LD20261209001]" {
		t.Fatalf("expected preserved notes, got %q", rc.Notes)
	}

	// 非本人尝试修改，返回 NotFound 防越权探测
	if _, err := svc.BindLiandongOrderNo(context.Background(), otherID, 1, "LD999999"); !errors.Is(err, ErrRedeemCodeNotFound) {
		t.Fatalf("expected ErrRedeemCodeNotFound for non-owner, got %v", err)
	}

	// 管理员调账记录不允许绑定链动订单号
	if _, err := svc.BindLiandongOrderNo(context.Background(), ownerID, 2, "LD999999"); err == nil {
		t.Fatalf("expected error for admin_balance record")
	}

	// 未使用卡密不允许绑定
	if _, err := svc.BindLiandongOrderNo(context.Background(), ownerID, 3, "LD999999"); !errors.Is(err, ErrRedeemCodeNotFound) {
		t.Fatalf("expected ErrRedeemCodeNotFound for unused code, got %v", err)
	}
}
