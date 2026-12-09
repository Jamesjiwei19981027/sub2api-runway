package service

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

const liandongOrderNoMaxLen = 64

var (
	liandongOrderNoPattern      = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)
	liandongTaggedNotePattern   = regexp.MustCompile(`\[LD:([A-Za-z0-9_-]{1,64})\]`)
	liandongLooseNotePatterns   = []*regexp.Regexp{
		regexp.MustCompile(`(?i)liandong_order_no\s*[:=]\s*([A-Za-z0-9_-]{4,64})`),
		regexp.MustCompile(`链动(?:小铺)?订单号?\s*[:：=]\s*([A-Za-z0-9_-]{4,64})`),
		regexp.MustCompile(`(?i)\bLD[:：]([A-Za-z0-9_-]{4,64})\b`),
	}
)

// NormalizeLiandongOrderNo 校验并规范化链动小铺订单号。
// 空字符串表示不绑定或清空关联；非空时要求 4~64 位字母/数字/短横线/下划线。
func NormalizeLiandongOrderNo(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > liandongOrderNoMaxLen || !liandongOrderNoPattern.MatchString(trimmed) {
		return "", infraerrors.BadRequest(
			"INVALID_LIANDONG_ORDER_NO",
			"invalid liandong order number: must be 4-64 letters, digits, '-' or '_'",
		)
	}
	return trimmed, nil
}

// ExtractLiandongOrderNo 从兑换码 notes 中提取已关联的链动小铺订单号。
// 同时兼容标准标记 [LD:<orderNo>] 以及管理员手工备注的常见格式。
func ExtractLiandongOrderNo(notes string) string {
	trimmed := strings.TrimSpace(notes)
	if trimmed == "" {
		return ""
	}
	if m := liandongTaggedNotePattern.FindStringSubmatch(trimmed); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	for _, re := range liandongLooseNotePatterns {
		if m := re.FindStringSubmatch(trimmed); len(m) == 2 {
			return strings.TrimSpace(m[1])
		}
	}
	return ""
}

// UpsertLiandongOrderNoInNotes 将链动订单号安全写入 notes（保留管理员原有备注）。
// 当 orderNo 为空时移除已有的 [LD:...] 标记。
func UpsertLiandongOrderNoInNotes(existingNotes, orderNo string) string {
	cleaned := liandongTaggedNotePattern.ReplaceAllString(existingNotes, "")
	cleaned = strings.TrimSpace(cleaned)
	// 清理因替换残留的多余分隔符或空格
	cleaned = strings.Trim(cleaned, "|")
	cleaned = strings.TrimSpace(cleaned)

	orderNo = strings.TrimSpace(orderNo)
	if orderNo == "" {
		return cleaned
	}
	tag := fmt.Sprintf("[LD:%s]", orderNo)
	if cleaned == "" {
		return tag
	}
	return cleaned + " " + tag
}

// RedeemWithLiandongOrder 兑换卡密并在成功后关联可选的链动小铺订单号。
func (s *RedeemService) RedeemWithLiandongOrder(ctx context.Context, userID int64, code, liandongOrderNo string) (*RedeemCode, error) {
	orderNo, err := NormalizeLiandongOrderNo(liandongOrderNo)
	if err != nil {
		return nil, err
	}

	redeemed, err := s.Redeem(ctx, userID, code)
	if err != nil {
		return nil, err
	}
	if orderNo == "" {
		return redeemed, nil
	}

	redeemed.Notes = UpsertLiandongOrderNoInNotes(redeemed.Notes, orderNo)
	if err := s.redeemRepo.Update(ctx, redeemed); err != nil {
		// 卡密已完成入账，备注写入失败仅记日志，避免前端误判为兑换失败导致重复提交
		logger.LegacyPrintf("service.redeem", "[Redeem] failed to persist liandong order no for code id=%d user=%d: %v", redeemed.ID, userID, err)
		return redeemed, nil
	}
	return redeemed, nil
}

// BindLiandongOrderNo 允许用户为自己已兑换的卡密记录绑定或更新链动小铺订单号。
func (s *RedeemService) BindLiandongOrderNo(ctx context.Context, userID, redeemID int64, liandongOrderNo string) (*RedeemCode, error) {
	if redeemID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_REDEEM_ID", "invalid redeem record id")
	}
	orderNo, err := NormalizeLiandongOrderNo(liandongOrderNo)
	if err != nil {
		return nil, err
	}

	rc, err := s.redeemRepo.GetByID(ctx, redeemID)
	if err != nil {
		return nil, err
	}
	// 严格校验归属与状态：非本人记录一律返回 NotFound，避免暴露他人记录 ID
	if rc.UsedBy == nil || *rc.UsedBy != userID || rc.Status != StatusUsed {
		return nil, ErrRedeemCodeNotFound
	}
	if rc.Type == AdjustmentTypeAdminBalance || rc.Type == AdjustmentTypeAdminConcurrency || rc.Type == RedeemTypeInvitation {
		return nil, infraerrors.BadRequest("REDEEM_ORDER_BIND_UNSUPPORTED", "cannot bind external order number to this record type")
	}

	rc.Notes = UpsertLiandongOrderNoInNotes(rc.Notes, orderNo)
	if err := s.redeemRepo.Update(ctx, rc); err != nil {
		return nil, fmt.Errorf("update redeem code liandong order no: %w", err)
	}
	return rc, nil
}
