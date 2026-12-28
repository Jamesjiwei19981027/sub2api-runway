package service

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const (
	MaxUpstreamStatementBytes = 32 << 20
	MaxUpstreamStatementRows  = 50000
)

var upstreamStatementMoney = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,8})?$`)

// Statement amounts are final USD debits, never multiplied by an account rate again.
type UpstreamStatementRow struct {
	Line      int       `json:"line"`
	Time      time.Time `json:"time"`
	Model     string    `json:"model"`
	RequestID string    `json:"request_id,omitempty"`
	Tokens    [4]int64  `json:"tokens"` // input, output, cache read, cache creation
	HasTokens bool      `json:"has_tokens"`
	Cost      string    `json:"cost"`
}

type UpstreamStatement struct {
	Digest     string
	Rows       []UpstreamStatementRow
	Start, End time.Time
}

type UpstreamCostCandidate struct {
	ID                 int64
	Time               time.Time
	Model, RequestID   string
	Tokens             [4]int64
	Cost, Paid, Source string
}

type UpstreamCostMatch struct {
	Line      int       `json:"line"`
	UsageID   int64     `json:"usage_id,omitempty"`
	Time      time.Time `json:"time"`
	Model     string    `json:"model"`
	Status    string    `json:"status"`
	Before    string    `json:"before"`
	After     string    `json:"after"`
	Paid      string    `json:"paid"`
	UsageTime time.Time `json:"usage_time"`
}

type UpstreamCostStatementResult struct {
	AccountID       int64               `json:"account_id"`
	ImportID        string              `json:"import_id,omitempty"`
	PreviewToken    string              `json:"preview_token"`
	Applied         bool                `json:"applied"`
	AlreadyImported bool                `json:"already_imported"`
	Matched         int                 `json:"matched"`
	Unmatched       int                 `json:"unmatched"`
	Conflicts       int                 `json:"conflicts"`
	Settled         int                 `json:"settled"`
	Before          string              `json:"before"`
	After           string              `json:"after"`
	Paid            string              `json:"paid"`
	Profit          string              `json:"profit"`
	Start           time.Time           `json:"start"`
	End             time.Time           `json:"end"`
	Reaggregated    bool                `json:"reaggregated"`
	Warning         string              `json:"warning,omitempty"`
	Items           []UpstreamCostMatch `json:"items"`
}

type UpstreamCostStatementRepository interface {
	ReconcileUpstreamStatement(context.Context, int64, int64, *UpstreamStatement, string, bool) (*UpstreamCostStatementResult, error)
	AccountCostSources(context.Context, []int64) (map[int64]string, error)
}

func ParseUpstreamStatement(content, timezone, currency string) (*UpstreamStatement, error) {
	if len(content) == 0 || len(content) > MaxUpstreamStatementBytes {
		return nil, fmt.Errorf("CSV 不能为空且不能超过 32 MiB")
	}
	if currency != "USD" {
		return nil, fmt.Errorf("目前只支持最终已扣款的 USD 账单")
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, fmt.Errorf("请选择有效的账单时区")
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(content, "\ufeff")))
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("无法读取 CSV 表头")
	}
	columns := map[string]int{}
	for i, v := range header {
		key := strings.ToLower(strings.TrimSpace(v))
		if _, exists := columns[key]; exists {
			return nil, fmt.Errorf("CSV 表头重复: %s", v)
		}
		columns[key] = i
	}
	for _, key := range []string{"time", "model", "billed cost"} {
		if _, ok := columns[key]; !ok {
			return nil, fmt.Errorf("CSV 缺少表头: %s", key)
		}
	}
	tokenHeaders := []string{"input tokens", "output tokens", "cache read tokens", "cache creation tokens"}
	hasTokens := true
	for _, h := range tokenHeaders {
		if _, ok := columns[h]; !ok {
			hasTokens = false
		}
	}
	_, hasID := columns["request id"]
	if !hasID && !hasTokens {
		return nil, fmt.Errorf("需要 Request ID 或完整的四项 Token 列进行逐笔匹配")
	}
	stmt := &UpstreamStatement{}
	for line := 2; ; line++ {
		record, readErr := r.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("CSV 第 %d 行格式错误", line)
		}
		if len(stmt.Rows) >= MaxUpstreamStatementRows {
			return nil, fmt.Errorf("每次最多导入 50000 行")
		}
		if len(record) < len(header) {
			return nil, fmt.Errorf("CSV 第 %d 行列数不足", line)
		}
		get := func(key string) string {
			if i, ok := columns[key]; ok {
				return strings.TrimSpace(record[i])
			}
			return ""
		}
		row := UpstreamStatementRow{Line: line, Model: get("model"), RequestID: get("request id"), HasTokens: hasTokens}
		if row.Model == "" || len(row.Model) > 256 || len(row.RequestID) > 256 {
			return nil, fmt.Errorf("第 %d 行模型或请求 ID 无效", line)
		}
		if c := get("currency"); c != "" && c != "USD" {
			return nil, fmt.Errorf("第 %d 行不是 USD 账单", line)
		}
		row.Time, err = time.Parse(time.RFC3339Nano, get("time"))
		if err != nil {
			row.Time, err = time.ParseInLocation("2006-01-02 15:04:05.999999999", get("time"), loc)
		}
		if err != nil {
			return nil, fmt.Errorf("第 %d 行时间无效", line)
		}
		if hasTokens {
			for i, h := range tokenHeaders {
				row.Tokens[i], err = strconv.ParseInt(get(h), 10, 64)
				if err != nil || row.Tokens[i] < 0 {
					return nil, fmt.Errorf("第 %d 行 Token 数无效", line)
				}
			}
		}
		if row.RequestID == "" && !hasTokens {
			return nil, fmt.Errorf("第 %d 行缺少匹配依据", line)
		}
		if !upstreamStatementMoney.MatchString(get("billed cost")) {
			return nil, fmt.Errorf("第 %d 行 Billed Cost 必须为非负普通小数，最多八位小数", line)
		}
		cost, moneyErr := decimal.NewFromString(get("billed cost"))
		if moneyErr != nil || cost.IsNegative() || cost.GreaterThan(decimal.NewFromInt(100000000)) || !cost.Equal(cost.Round(8)) {
			return nil, fmt.Errorf("第 %d 行 Billed Cost 无效，最多八位小数", line)
		}
		row.Cost = cost.StringFixed(8)
		if stmt.Start.IsZero() || row.Time.Before(stmt.Start) {
			stmt.Start = row.Time
		}
		if row.Time.After(stmt.End) {
			stmt.End = row.Time
		}
		stmt.Rows = append(stmt.Rows, row)
	}
	if len(stmt.Rows) == 0 {
		return nil, fmt.Errorf("CSV 没有账单记录")
	}
	if stmt.End.Sub(stmt.Start) > 31*24*time.Hour {
		return nil, fmt.Errorf("每次账单时间跨度不能超过 31 天")
	}
	digest := sha256.Sum256([]byte(currency + "\x00" + timezone + "\x00" + content))
	stmt.Digest = hex.EncodeToString(digest[:])
	return stmt, nil
}

func MatchUpstreamStatement(accountID int64, stmt *UpstreamStatement, candidates []UpstreamCostCandidate) (*UpstreamCostStatementResult, error) {
	result := &UpstreamCostStatementResult{AccountID: accountID, Start: stmt.Start, End: stmt.End, Items: make([]UpstreamCostMatch, len(stmt.Rows))}
	// Index by exact upstream model + tokens, or explicit upstream request ID.
	byID := map[string][]int{}
	byTokens := map[string][]int{}
	key := func(model string, tokens [4]int64) string { return fmt.Sprintf("%s\x00%v", model, tokens) }
	for i, c := range candidates {
		if c.RequestID != "" {
			byID[c.RequestID] = append(byID[c.RequestID], i)
		}
		k := key(c.Model, c.Tokens)
		byTokens[k] = append(byTokens[k], i)
	}
	used := map[int64][]int{}
	for i, row := range stmt.Rows {
		item := UpstreamCostMatch{Line: row.Line, Time: row.Time, Model: row.Model, Status: "unmatched", After: row.Cost, Before: "0.00000000", Paid: "0.00000000"}
		indices := byTokens[key(row.Model, row.Tokens)]
		if row.RequestID != "" {
			indices = byID[row.RequestID]
		}
		matches := []int{}
		for _, index := range indices {
			c := candidates[index]
			if c.Model != row.Model || (row.HasTokens && c.Tokens != row.Tokens) {
				continue
			}
			if delta := c.Time.Sub(row.Time); delta < -2*time.Second || delta > 2*time.Second {
				continue
			}
			matches = append(matches, index)
		}
		if len(matches) > 1 {
			item.Status = "ambiguous"
		}
		if len(matches) == 1 {
			c := candidates[matches[0]]
			before, err := decimal.NewFromString(c.Cost)
			if err != nil {
				return nil, err
			}
			paid, err := decimal.NewFromString(c.Paid)
			if err != nil {
				return nil, err
			}
			item.UsageID, item.UsageTime, item.Before, item.Paid, item.Status = c.ID, c.Time, before.StringFixed(8), paid.StringFixed(8), "matched"
			if c.Source == "statement" {
				item.Status = "conflict"
				if before.Equal(decimal.RequireFromString(row.Cost)) {
					item.Status = "settled"
				}
			}
			used[c.ID] = append(used[c.ID], i)
		}
		result.Items[i] = item
	}
	for _, indices := range used {
		if len(indices) > 1 {
			for _, i := range indices {
				result.Items[i].Status = "duplicate"
			}
		}
	}
	before, after, paid := decimal.Zero, decimal.Zero, decimal.Zero
	for _, item := range result.Items {
		switch item.Status {
		case "matched":
			result.Matched++
			before = before.Add(decimal.RequireFromString(item.Before))
			after = after.Add(decimal.RequireFromString(item.After))
			paid = paid.Add(decimal.RequireFromString(item.Paid))
		case "settled":
			result.Settled++
		case "unmatched":
			result.Unmatched++
		default:
			result.Conflicts++
		}
	}
	result.Before, result.After, result.Paid, result.Profit = before.StringFixed(8), after.StringFixed(8), paid.StringFixed(8), paid.Sub(after).StringFixed(8)
	data, err := json.Marshal(result.Items)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(append([]byte(fmt.Sprintf("%d:%s:", accountID, stmt.Digest)), data...))
	result.PreviewToken = hex.EncodeToString(digest[:])
	return result, nil
}

func (s *DashboardService) ReconcileUpstreamStatement(ctx context.Context, accountID, operatorID int64, stmt *UpstreamStatement, token string, apply bool) (*UpstreamCostStatementResult, error) {
	if s == nil {
		return nil, fmt.Errorf("统计服务不可用")
	}
	repo, ok := s.usageRepo.(UpstreamCostStatementRepository)
	if !ok {
		return nil, fmt.Errorf("账单仓储不可用")
	}
	result, err := repo.ReconcileUpstreamStatement(ctx, accountID, operatorID, stmt, token, apply)
	if err != nil || !apply {
		return result, err
	}
	// Also retry aggregation on idempotent replay, e.g. after a client disconnect.
	if result.Matched > 0 && s.aggRepo != nil {
		aggCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultDashboardAggregationTimeout)
		defer cancel()
		if aggErr := s.aggRepo.RecomputeRange(aggCtx, stmt.Start.Add(-2*time.Second), stmt.End.Add(3*time.Second)); aggErr != nil {
			result.Warning = "实账成本已保存，聚合报表刷新失败，请稍后重试本次导入"
		} else {
			result.Reaggregated = true
		}
	}
	s.InvalidateStatsCache(context.WithoutCancel(ctx))
	return result, nil
}

func (s *UsageService) AccountCostSourceMap(ctx context.Context, ids []int64) (map[int64]string, error) {
	repo, ok := s.usageRepo.(UpstreamCostStatementRepository)
	if !ok {
		return map[int64]string{}, nil
	}
	return repo.AccountCostSources(ctx, ids)
}
