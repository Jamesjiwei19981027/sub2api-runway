package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Runway 网站订阅渠道（app.runwayml.com）。
//
// 嵌入方式：仿 Seedance 前例（docs/seedance-api.md、seedance.go）。Runway 端点
// 复用 GrokMediaEndpoint 类型与 handleGrokMedia 调度/任务绑定/计费声明链，
// 但上游不是 Ark / xAI 的 API Key，而是网站登录态（Bearer JWT）驱动的
// Runway Web Adapter。
//
// M0 状态（必须如实标注）：M0 动态抓包已闭环（见
// ~/workspace/runway-sub2api/M0-seedance-har-analysis.md）：Seedance 2.5
// 文生流程、鉴权（Bearer JWT）、费率（720p 实测 30 credits/秒）均已实核，
// 真实实现为 runway_web.go 的 WebRunwayAdapter；默认仍为显式未验证的
// 占位实现（UnverifiedRunwayAdapter），须经 SetRunwayAdapter 注入真实
// Adapter 后才可真实生成，绝不编造内部接口路径。

const (
	RunwayEndpointCreate GrokMediaEndpoint = "runway_create"
	RunwayEndpointStatus GrokMediaEndpoint = "runway_status"
	RunwayEndpointDelete GrokMediaEndpoint = "runway_delete"
	// RunwayEndpointContent 代理下载成片（与 Grok 视频 content 同义）。
	RunwayEndpointContent GrokMediaEndpoint = "runway_content"

	OpenAIEndpointCapabilityRunway OpenAIEndpointCapability = "runway"
)

// Runway 网站端费率（credits/秒）。
// Seedance 2.5：720p 实测 30/s（M0，2026-12-05，两次 5 秒 720p 生成各 150
// credits）；1080p 68/s 为网站 UI 报价（1080p/10 秒 680 credits），未以
// 真实生成验证，见 RunwayCreditsForResolution。
// Gen-4.5 12/s、Gen-4 12/s、Turbo 5/s 仍为网站生成页费率，未实核。
const (
	RunwayCreditsPerSecondGen45    = 12 // Gen-4.5（未实核）
	RunwayCreditsPerSecondGen4     = 12 // Gen-4（未实核）
	RunwayCreditsPerSecondTurbo    = 5  // Gen-4 Turbo（未实核）
	RunwayCreditsPerSecondSeedance = 30 // 网站内 Seedance 2.5，720p 实测（M0 已实核）
)

// Runway 模型名（下游公开名）。
const (
	RunwayModelGen45      = "gen4.5"
	RunwayModelGen4Turbo  = "gen4_turbo"
	RunwayModelGen4       = "gen4"
	RunwayModelSeedance25 = "seedance-2-5"
	RunwayModelKling      = "kling"
	RunwayModelVeo        = "veo"
)

// ErrRunwayWebAPINotVerified 表示网站内部接口尚未经 M0 抓包确认，
// 任何真实生成调用都必须先失败，而不是猜一个接口地址去试。
var ErrRunwayWebAPINotVerified = errors.New("runway web API is not verified yet: M0 packet-capture PoC has not confirmed the internal endpoints")

func (e GrokMediaEndpoint) IsRunway() bool {
	return e == RunwayEndpointCreate || e == RunwayEndpointStatus ||
		e == RunwayEndpointDelete || e == RunwayEndpointContent
}

// RunwayTaskKey isolates ownership and billing keys from other video providers.
// 与 SeedanceTaskKey 同义：Redis 任务绑定与用量去重的键前缀。
// 幂等：已带 "runway:" 前缀的不再叠加（handler 层可能已包过一次）。
func RunwayTaskKey(id string) string {
	id = strings.TrimSpace(id)
	if strings.HasPrefix(id, "runway:") {
		return id
	}
	return "runway:" + id
}

// RunwayCreditsPerSecond 返回模型每秒消耗的网站 credits；未知模型返回 -1。
func RunwayCreditsPerSecond(model string) int {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case RunwayModelGen45, RunwayModelGen4:
		return RunwayCreditsPerSecondGen45
	case RunwayModelGen4Turbo:
		return RunwayCreditsPerSecondTurbo
	case RunwayModelSeedance25:
		return RunwayCreditsPerSecondSeedance
	default:
		return -1
	}
}

// RunwayCreditsFor 计算一次生成的网站 credits；模型未知或时长非法返回 -1。
// 时长接受 2–10 秒，与 ParseRunwayRequest 一致（缺省 5 秒）；1 秒及以下
// 拒绝，调用方 fail-closed、不扣费。按 720p 费率计（RunwayCreditsForResolution
// 的空分辨率口径）。
func RunwayCreditsFor(model string, durationSeconds int) int {
	return RunwayCreditsForResolution(model, durationSeconds, "")
}

// RunwayCreditsForResolution 按分辨率计算一次生成的网站 credits。
// Seedance 2.5：720p→30/s（M0 实测），1080p→68/s（网站 UI 报价，
// 1080p/10 秒 680 credits，未以真实生成验证）；空分辨率按 720p 计。
// 其他模型不分分辨率（Gen-4.5/Gen-4 12/s、Turbo 5/s）。模型未知或
// 时长不在 2–10 秒返回 -1。
func RunwayCreditsForResolution(model string, durationSeconds int, resolution string) int {
	if durationSeconds < 2 || durationSeconds > 10 {
		return -1
	}
	if strings.EqualFold(strings.TrimSpace(model), RunwayModelSeedance25) {
		switch strings.ToLower(strings.TrimSpace(resolution)) {
		case "", "720p":
			return RunwayCreditsPerSecondSeedance * durationSeconds
		case "1080p":
			// 68/s：UI 报价，未实测。
			return 68 * durationSeconds
		default:
			return -1
		}
	}
	perSecond := RunwayCreditsPerSecond(model)
	if perSecond < 0 {
		return -1
	}
	return perSecond * durationSeconds
}

// RunwayCreateRequest 是 Adapter 层的创建请求（已归一化，与下游协议无关）。
type RunwayCreateRequest struct {
	Model           string
	Prompt          string
	DurationSeconds int
	Ratio           string // 如 "16:9" / "9:16"
	Resolution      string // 如 "720p" / "1080p"，空为默认
	ImageURL        string // 图生视频的首帧 URL（或已上传资产标识）
	ImageDataURL    string // 图生视频的首帧 data URL（小图直传时）
	Seed            *int64
}

// RunwayTask 是 Adapter 层返回的任务状态（已归一化）。
type RunwayTask struct {
	ID              string
	Status          string // queued / running / succeeded / failed / cancelled
	Model           string
	DurationSeconds int
	VideoURL        string
	ThumbnailURL    string
	FailureReason   string
}

func (t RunwayTask) IsTerminal() bool {
	switch t.Status {
	case "succeeded", "failed", "cancelled":
		return true
	default:
		return false
	}
}

// RunwayWebAdapter 是网站订阅的 transport 接口，可插拔：
//   - WebRunwayAdapter（runway_web.go，M0 已实核的 Seedance 2.5 实现）
//   - Playwright 无头浏览器（备选，驱动真浏览器像人一样生成）
//
// Adapter 只负责“用一个登录态把任务跑完”，不负责 sub2api 的账号调度、
// 计费、任务绑定——那些由 handleGrokMedia / ForwardRunway 负责。
// Adapter 实现里永远不要记录 access token / 完整请求体。
type RunwayWebAdapter interface {
	CreateTask(ctx context.Context, session RunwaySession, req RunwayCreateRequest) (RunwayTask, error)
	GetTask(ctx context.Context, session RunwaySession, taskID string) (RunwayTask, error)
	DeleteTask(ctx context.Context, session RunwaySession, taskID string) error
	// GetCredits 返回 workspace 剩余 credits；不支持时返回 -1, nil。
	GetCredits(ctx context.Context, session RunwaySession) (int, error)
}

// RunwaySession 是单个 Runway 网站订阅账号的登录态（不含真实凭据值时为空）。
type RunwaySession struct {
	AccessToken string // 网站 Bearer JWT（加密保存，永不进日志/文档）。
	// M0 静态逆向实核：鉴权是 Authorization: Bearer <JWT>，host 为
	// https://api.runwayml.com，JWT 的 id claim 即 workspace/team id；
	// cookie 在逆向代码里一次未出现。JWT 无刷新，过期只能人工重导。
	WorkspaceID string // 如团队/工作区标识
	TeamID      string // 工作区短标识（M0 已实核：JWT 的 id claim 即 team id，
	// 与 x-runway-workspace、asTeamId 同值）。
}

// DefaultRunwayAdapter 是当前生效的 Adapter；默认是未验证占位。
// 测试与 M0 完成后的真实实现通过 SetRunwayAdapter 注入。
var defaultRunwayAdapter RunwayWebAdapter = NewUnverifiedRunwayAdapter()

// SetRunwayAdapter 注入 Adapter（启动时由真实实现调用，测试可注入 fake）。
func SetRunwayAdapter(a RunwayWebAdapter) {
	if a != nil {
		defaultRunwayAdapter = a
	}
}

// RunwayAdapter 返回当前 Adapter。
func RunwayAdapter() RunwayWebAdapter { return defaultRunwayAdapter }

// UnverifiedRunwayAdapter 是 M0 完成前的占位实现：任何调用都明确失败，
// 防止在接口未确认的情况下猜地址、猜字段去调上游。
type UnverifiedRunwayAdapter struct{}

func NewUnverifiedRunwayAdapter() *UnverifiedRunwayAdapter { return &UnverifiedRunwayAdapter{} }

func (a *UnverifiedRunwayAdapter) CreateTask(ctx context.Context, session RunwaySession, req RunwayCreateRequest) (RunwayTask, error) {
	return RunwayTask{}, ErrRunwayWebAPINotVerified
}

func (a *UnverifiedRunwayAdapter) GetTask(ctx context.Context, session RunwaySession, taskID string) (RunwayTask, error) {
	return RunwayTask{}, ErrRunwayWebAPINotVerified
}

func (a *UnverifiedRunwayAdapter) DeleteTask(ctx context.Context, session RunwaySession, taskID string) error {
	return ErrRunwayWebAPINotVerified
}

func (a *UnverifiedRunwayAdapter) GetCredits(ctx context.Context, session RunwaySession) (int, error) {
	return -1, ErrRunwayWebAPINotVerified
}

// ParseRunwayRequest 解析 Runway Dev API 兼容格式的创建请求：
// POST /v1/text_to_video 与 POST /v1/image_to_video。
// 接受 prompt_text 与 prompt 两种提示词字段名；image 字段接受 URL 或 data URL。
func ParseRunwayRequest(body []byte) (RunwayCreateRequest, error) {
	var req RunwayCreateRequest
	if !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return req, fmt.Errorf("request body must be a JSON object")
	}
	model := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	if model == "" {
		return req, fmt.Errorf("model is required")
	}
	prompt := strings.TrimSpace(gjson.GetBytes(body, "prompt_text").String())
	if prompt == "" {
		prompt = strings.TrimSpace(gjson.GetBytes(body, "prompt").String())
	}
	if prompt == "" {
		return req, fmt.Errorf("prompt_text is required")
	}
	duration := int(gjson.GetBytes(body, "duration").Int())
	if duration == 0 {
		duration = int(gjson.GetBytes(body, "duration_seconds").Int())
	}
	if duration == 0 {
		duration = 5
	}
	if duration < 2 || duration > 10 {
		return req, fmt.Errorf("duration must be between 2 and 10 seconds")
	}
	if RunwayCreditsPerSecond(model) < 0 {
		return req, fmt.Errorf("unsupported runway model: %s", model)
	}
	req.Model = model
	req.Prompt = prompt
	req.DurationSeconds = duration
	req.Ratio = strings.TrimSpace(gjson.GetBytes(body, "ratio").String())
	if req.Ratio == "" {
		req.Ratio = "16:9"
	}
	req.Resolution = strings.TrimSpace(gjson.GetBytes(body, "resolution").String())
	image := strings.TrimSpace(gjson.GetBytes(body, "image").String())
	if image == "" {
		image = strings.TrimSpace(gjson.GetBytes(body, "image_url").String())
	}
	if strings.HasPrefix(image, "data:") {
		req.ImageDataURL = image
	} else {
		req.ImageURL = image
	}
	if seed := gjson.GetBytes(body, "seed"); seed.Exists() && seed.Type != gjson.Null {
		v := seed.Int()
		req.Seed = &v
	}
	return req, nil
}

// RunwaySessionFromAccount 从 sub2api 账号凭据构造登录态。
// 凭据键：access_token（网站 Bearer JWT，加密保存）、workspace_id、team_id。
// 不返回、不记录真实 cookie 值以外的任何内容。
func RunwaySessionFromAccount(account *Account) RunwaySession {
	if account == nil {
		return RunwaySession{}
	}
	return RunwaySession{
		AccessToken: strings.TrimSpace(account.GetCredential("access_token")),
		WorkspaceID: strings.TrimSpace(account.GetCredential("workspace_id")),
		TeamID:      strings.TrimSpace(account.GetCredential("team_id")),
	}
}

// IsRunwayAccount 报告账号是否为 Runway 网站订阅账号。
func (a *Account) IsRunwayAccount() bool {
	return a != nil && a.Platform == PlatformRunway && a.Type == AccountTypeSession
}

// ForwardRunway 经 Adapter 转发 Runway 异步视频任务（仿 ForwardSeedance）。
// 创建不扣费；状态查询到 succeeded 后由调用方（prepareRunwayCompletionBilling）
// 按 RunwayCreditsFor 扣费；失败/排队/运行中不扣费；不重试已提交的创建请求。
func (s *OpenAIGatewayService) ForwardRunway(ctx context.Context, c *gin.Context, account *Account, endpoint GrokMediaEndpoint, taskID string, body []byte) (*OpenAIForwardResult, error) {
	if !account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityRunway) || !endpoint.IsRunway() {
		return nil, fmt.Errorf("runway requires a Runway subscription (session) account with the runway capability enabled")
	}
	session := RunwaySessionFromAccount(account)
	if session.AccessToken == "" {
		return nil, fmt.Errorf("runway account missing access_token")
	}
	adapter := RunwayAdapter()
	if adapter == nil {
		return nil, ErrRunwayWebAPINotVerified
	}
	started := time.Now()
	result := &OpenAIForwardResult{Duration: time.Since(started)}

	switch endpoint {
	case RunwayEndpointCreate:
		req, parseErr := ParseRunwayRequest(body)
		if parseErr != nil {
			return nil, parseErr
		}
		upstreamModel := account.GetMappedModel(req.Model)
		if upstreamModel != "" {
			req.Model = upstreamModel
		}
		task, err := adapter.CreateTask(ctx, session, req)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(task.ID) == "" {
			return nil, fmt.Errorf("runway create response missing task ID")
		}
		result.Model = req.Model
		result.BillingModel = req.Model
		result.UpstreamModel = req.Model
		result.VideoDurationSeconds = req.DurationSeconds
		result.ResponseID = RunwayTaskKey(task.ID)
		writeRunwayJSON(c, http.StatusOK, map[string]any{
			"id": task.ID, "status": task.Status, "model": req.Model,
			"duration": req.DurationSeconds,
		})
		return result, nil

	case RunwayEndpointStatus, RunwayEndpointContent:
		id := strings.TrimSpace(strings.TrimPrefix(taskID, "runway:"))
		if id == "" {
			return nil, fmt.Errorf("runway task ID is required")
		}
		task, err := adapter.GetTask(ctx, session, id)
		if err != nil {
			return nil, err
		}
		result.Model = task.Model
		result.BillingModel = task.Model
		result.UpstreamModel = task.Model
		result.VideoDurationSeconds = task.DurationSeconds
		result.ResponseID = RunwayTaskKey(task.ID)
		if task.Status == "succeeded" && task.VideoURL != "" {
			result.VideoCount = 1
			if credits := RunwayCreditsFor(task.Model, task.DurationSeconds); credits > 0 {
				// 计费口径：以网站 credits 数作为 output_tokens（与 Grok 视频
				// 按秒计费族同理），分组视频单价按 runway 计费族配置。
				result.Usage.OutputTokens = credits
			}
		}
		writeRunwayJSON(c, http.StatusOK, runwayTaskResponse(task))
		return result, nil

	case RunwayEndpointDelete:
		id := strings.TrimSpace(strings.TrimPrefix(taskID, "runway:"))
		if id == "" {
			return nil, fmt.Errorf("runway task ID is required")
		}
		if err := adapter.DeleteTask(ctx, session, id); err != nil {
			return nil, err
		}
		result.ResponseID = RunwayTaskKey(id)
		writeRunwayJSON(c, http.StatusOK, map[string]any{"id": id, "status": "cancelled"})
		return result, nil
	}
	return nil, fmt.Errorf("unsupported runway endpoint: %s", endpoint)
}

func runwayTaskResponse(task RunwayTask) map[string]any {
	out := map[string]any{
		"id": task.ID, "status": task.Status, "model": task.Model,
		"duration": task.DurationSeconds,
	}
	if task.VideoURL != "" {
		out["video_url"] = task.VideoURL
		// 兼容 Dev API 的 output 字段形态。
		out["output"] = []string{task.VideoURL}
	}
	if task.FailureReason != "" {
		out["failure_reason"] = task.FailureReason
	}
	return out
}

func writeRunwayJSON(c *gin.Context, status int, payload map[string]any) {
	if c == nil {
		return
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	c.Data(status, "application/json", body)
}
