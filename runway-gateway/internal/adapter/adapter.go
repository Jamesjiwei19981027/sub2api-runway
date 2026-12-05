// Package adapter 是 Runway 网站订阅的 transport 层（M1 独立网关）。
//
// 与 sub2api fork 内 backend/internal/service/runway.go 的 RunwayWebAdapter
// 同形：Adapter 只负责“用一个登录态把任务跑完”，不负责计费、任务绑定、
// 调度——那些由 handler / store 负责。
//
// M0 状态：静态逆向已完成（见 ../../M0-reverse-engineering.md），
// Seedance 2.5 动态抓包已于 2026-12-05 闭环（见 ../../M0-seedance-har-analysis.md）。
// 网站内部接口 host 为 https://api.runwayml.com，
// 鉴权为 Authorization: Bearer <JWT>（JWT 的 id claim 即 team id），
// 不是 session cookie。已实测确认的端点（Seedance 2.5 文生）：
//
//	POST /v1/sessions → POST /v1/sessions/{id}/assetGroup → POST /v1/tasks
//	（taskType seedance_2_5）→ GET /v1/tasks/{id}（轮询）
//	GET /v1/profile/features（余额 = permitted - used）
//	POST /v1/billing/estimate_feature_cost_credits（计价，150 credits / 5 秒 720p）
//
// Gen-4.5 的 taskType 与完整 options 未确认，因此 WebAdapter 只支持
// seedance-2-5，其他模型一律明确拒绝（fail-closed），绝不猜接口去试。
// 删除端点 HAR 未确认，DeleteTask 明确返回未支持错误，绝不猜测端点。
package adapter

import (
	"context"
	"errors"
	"strings"
)

// ErrNotVerified 表示网站内部接口尚未经 M0 动态抓包确认。
var ErrNotVerified = errors.New("runway web API not verified: M0 dynamic packet capture has not confirmed the internal endpoints")

// Session 是单个 Runway 网站订阅账号的登录态。
// AccessToken 为网站 Bearer JWT（加密保存，永不进日志/文档/代码）。
type Session struct {
	AccessToken string
	WorkspaceID string
	TeamID      string // JWT id claim 的数值（字符串化），待 M0 实核
}

// CreateRequest 是归一化的创建请求。
type CreateRequest struct {
	Model           string
	Prompt          string
	DurationSeconds int
	Ratio           string
	Resolution      string
	ImageURL        string
	ImageDataURL    string
}

// Task 是归一化的任务状态。
type Task struct {
	ID              string
	Status          string // queued / running / succeeded / failed / cancelled（网站侧为 SUCCEEDED / FAILED / CANCELED 等，待 M0 核对大小写）
	Model           string
	DurationSeconds int
	VideoURL        string
	FailureReason   string
}

func (t Task) IsTerminal() bool {
	switch strings.ToUpper(t.Status) {
	case "SUCCEEDED", "FAILED", "CANCELED", "CANCELLED":
		return true
	default:
		return false
	}
}

// Adapter 是可插拔的 transport 接口。
type Adapter interface {
	CreateTask(ctx context.Context, session Session, req CreateRequest) (Task, error)
	GetTask(ctx context.Context, session Session, taskID string) (Task, error)
	DeleteTask(ctx context.Context, session Session, taskID string) error
	// GetCredits 返回 workspace 剩余 credits；不支持时返回 -1, nil。
	GetCredits(ctx context.Context, session Session) (int, error)
}

// CreditsPerSecond 返回模型每秒消耗的网站 credits；未知模型返回 -1。
// Gen-4.5 12/s、Gen-4 Turbo 5/s 与 Dev API 价目一致；
// Seedance 2.5 按 720p 档 30/s：M0 HAR 实测 5 秒 720p 有音频 = 150 credits，
// 两次真实生成扣费一致。1080p 档不在此函数口径内，见 CreditsForResolution。
func CreditsPerSecond(model string) int {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "gen4.5", "gen4":
		return 12
	case "gen4_turbo":
		return 5
	case "seedance-2-5":
		return 30
	default:
		return -1
	}
}

// CreditsForResolution 按分辨率计算一次生成的网站 credits；模型未知、
// 时长非法或分辨率未知返回 -1。
// Seedance 2.5：720p → 30 credits/秒（HAR 实测，5 秒 = 150）；
// 1080p → 68 credits/秒（仅网站 UI 报价，1080p/10 秒 680 credits，
// 未以真实生成验证，不得当作已核实的账）；空分辨率按 720p 计。
// 非 Seedance 模型不区分分辨率，走 CreditsPerSecond 口径。
func CreditsForResolution(model string, durationSeconds int, resolution string) int {
	if durationSeconds <= 0 || durationSeconds > 10 {
		return -1
	}
	if strings.ToLower(strings.TrimSpace(model)) == "seedance-2-5" {
		switch strings.ToLower(strings.TrimSpace(resolution)) {
		case "", "720p":
			return 30 * durationSeconds
		case "1080p":
			return 68 * durationSeconds
		default:
			return -1
		}
	}
	perSecond := CreditsPerSecond(model)
	if perSecond < 0 {
		return -1
	}
	return perSecond * durationSeconds
}

// CreditsFor 计算一次生成的网站 credits；模型未知或时长非法返回 -1。
// Seedance 2.5 按 720p 默认档 30/s 计；需按分辨率计价时用 CreditsForResolution。
func CreditsFor(model string, durationSeconds int) int {
	return CreditsForResolution(model, durationSeconds, "")
}

// UnverifiedAdapter 是 M0 完成前的占位实现：任何调用都明确失败。
type UnverifiedAdapter struct{}

func NewUnverifiedAdapter() *UnverifiedAdapter { return &UnverifiedAdapter{} }

func (a *UnverifiedAdapter) CreateTask(ctx context.Context, session Session, req CreateRequest) (Task, error) {
	return Task{}, ErrNotVerified
}

func (a *UnverifiedAdapter) GetTask(ctx context.Context, session Session, taskID string) (Task, error) {
	return Task{}, ErrNotVerified
}

func (a *UnverifiedAdapter) DeleteTask(ctx context.Context, session Session, taskID string) error {
	return ErrNotVerified
}

func (a *UnverifiedAdapter) GetCredits(ctx context.Context, session Session) (int, error) {
	return -1, ErrNotVerified
}

// FakeAdapter 是测试与联调用的内存假实现：不触网、不花 credits。
// CreateTask 立即返回 queued 任务；GetTask 返回 succeeded + 固定视频 URL。
type FakeAdapter struct {
	VideoURL string
}

func (f *FakeAdapter) CreateTask(ctx context.Context, session Session, req CreateRequest) (Task, error) {
	return Task{ID: "fake-task-1", Status: "queued", Model: req.Model, DurationSeconds: req.DurationSeconds}, nil
}

func (f *FakeAdapter) GetTask(ctx context.Context, session Session, taskID string) (Task, error) {
	url := f.VideoURL
	if url == "" {
		url = "https://example.com/fake-video.mp4"
	}
	return Task{ID: taskID, Status: "succeeded", Model: "gen4_turbo", DurationSeconds: 5, VideoURL: url}, nil
}

func (f *FakeAdapter) DeleteTask(ctx context.Context, session Session, taskID string) error {
	return nil
}

func (f *FakeAdapter) GetCredits(ctx context.Context, session Session) (int, error) { return 6906, nil }
