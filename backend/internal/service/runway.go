package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Runway 网站订阅渠道（app.runwayml.com）。
//
// The Web adapter is based on the supplied third-party implementation, whose
// author reports a Seedance 2.5 packet-capture test. Local verification uses
// mocks; a live upstream acceptance test is still required before public use.
// Public routes use RunwayVideoService for durable ownership and USD settlement.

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

// Runway 模型名（下游公开名，覆盖 Runway 官网全部 41 个视频模型）。
const (
	RunwayModelGen45      = "gen4.5"
	RunwayModelGen4Turbo  = "gen4_turbo"
	RunwayModelGen4       = "gen4"
	RunwayModelSeedance25 = "seedance-2-5"
	RunwayModelKling4     = "kling_4"
	RunwayModelKling      = "kling"
	RunwayModelVeo        = "veo"

	// ByteDance Seedance 系列
	RunwayModelSeedance25Flash = "seedance-2-5-flash"
	RunwayModelSeedance2       = "seedance-2"
	RunwayModelSeedance2Fast   = "seedance-2-fast"
	RunwayModelSeedance2Mini   = "seedance-2-mini"

	// Kling 系列
	RunwayModelKling4Flash          = "kling_4_flash"
	RunwayModelKling30Turbo         = "kling_3_0_turbo"
	RunwayModelKling30Standard      = "kling_3_0_standard"
	RunwayModelKling30Pro           = "kling_3_0_pro"
	RunwayModelKling304K            = "kling_3_0_4k"
	RunwayModelKlingO3Standard      = "kling_o3_standard"
	RunwayModelKlingO3Pro           = "kling_o3_pro"
	RunwayModelKlingO34K            = "kling_o3_4k"
	RunwayModelKling26Pro           = "kling_2_6_pro"
	RunwayModelKling25TurboPro      = "kling_2_5_turbo_pro"
	RunwayModelKling25TurboStandard = "kling_2_5_turbo_standard"

	// Google 系列
	RunwayModelVeo31             = "veo3_1"
	RunwayModelGeminiOmni12Flash = "gemini_omni_1_2_flash"
	RunwayModelGeminiOmni11Flash = "gemini_omni_1_1_flash"
	RunwayModelGeminiOmniFlash   = "gemini_omni_flash"

	// Alibaba 系列
	RunwayModelHappyWan      = "happywan"
	RunwayModelHappyWanPrime = "happywan_prime"
	RunwayModelWan30         = "wan_3_0"
	RunwayModelWan30Prime    = "wan_3_0_prime"
	RunwayModelHappyHorse10  = "happyhorse_1_0"
	RunwayModelWan26         = "wan_2_6"
	RunwayModelWan26Flash    = "wan_2_6_flash"

	// xAI 系列
	RunwayModelXAIVideo15     = "xai_video_generation_1_5"
	RunwayModelXAIVideo15Lite = "xai_video_generation_1_5_lite"
	RunwayModelXAIVideo       = "xai_video_generation"

	// MiniMax 系列
	RunwayModelMinimaxH3          = "minimax_hailuo_3_0"
	RunwayModelMinimaxH3Highspeed = "minimax_h3_highspeed"
	RunwayModelMinimaxH3Lite      = "minimax_h3_lite"
	RunwayModelMinimaxH3Max       = "minimax_h3_max"

	// Lightricks LTX 系列
	RunwayModelLTX25Pro  = "ltx_2_5_pro"
	RunwayModelLTX25Fast = "ltx_2_5_fast"

	// Black Forest Labs 系列
	RunwayModelFlux3Video = "flux_3_video"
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

// RunwayCreditsPerSecond 返回模型默认分辨率下每秒消耗的网站 credits（四舍五入取整）；未知模型返回 -1。
func RunwayCreditsPerSecond(model string) int {
	spec, ok := LookupRunwayModelSpec(model)
	if !ok {
		return -1
	}
	rate, ok := spec.CreditsPerSecond[spec.DefaultResolution]
	if !ok || rate <= 0 {
		return -1
	}
	return int(rate + 0.5)
}

// RunwayCreditsFor 计算一次生成的网站 credits；模型未知或时长非法返回 -1。
// 按模型默认分辨率费率计（RunwayCreditsForResolution 的空分辨率口径）。
func RunwayCreditsFor(model string, durationSeconds int) int {
	return RunwayCreditsForResolution(model, durationSeconds, "")
}

// RunwayCreditsForResolution 按分辨率计算一次生成的网站 credits。
// 全部模型费率均基于 api.runwayml.com/v1/billing/estimate_feature_cost_credits 实测校准。
func RunwayCreditsForResolution(model string, durationSeconds int, resolution string) int {
	spec, ok := LookupRunwayModelSpec(model)
	if !ok {
		return -1
	}
	// Seedance 2.5 保留 2 秒会计下限以兼容历史已受理任务对账。
	if spec.ID == RunwayModelSeedance25 {
		if durationSeconds < 2 || durationSeconds > 30 {
			return -1
		}
		res, ok := NormalizeRunwayResolution(spec, resolution)
		if !ok {
			return -1
		}
		rate, ok := spec.CreditsPerSecond[res]
		if !ok || rate <= 0 {
			return -1
		}
		return int(rate*float64(durationSeconds) + 0.5)
	}
	return RunwayCreditsForSpec(spec, durationSeconds, resolution)
}

// RunwayImageInput 表示单张输入图片（公网 HTTPS URL 或 base64 data URL），
// 可用于首帧、尾帧或多图参考（reference_images，顺序对应提示词中的 @图片1/@Image 1...）。
type RunwayImageInput struct {
	URL     string `json:"url,omitempty"`
	DataURL string `json:"data_url,omitempty"`
	Tag     string `json:"tag,omitempty"`
}

// IsEmpty 报告该图片输入是否为空。
func (in RunwayImageInput) IsEmpty() bool {
	return strings.TrimSpace(in.URL) == "" && strings.TrimSpace(in.DataURL) == ""
}

// Raw 返回原始 URL 或 DataURL 字符串。
func (in RunwayImageInput) Raw() string {
	if s := strings.TrimSpace(in.DataURL); s != "" {
		return s
	}
	return strings.TrimSpace(in.URL)
}

func runwayImageInputFromRaw(raw, tag string) RunwayImageInput {
	raw = strings.TrimSpace(raw)
	tag = strings.TrimSpace(tag)
	if strings.HasPrefix(strings.ToLower(raw), "data:") {
		return RunwayImageInput{DataURL: raw, Tag: tag}
	}
	return RunwayImageInput{URL: raw, Tag: tag}
}

// RunwayCreateRequest 是 Adapter 层的创建请求（已归一化，与下游协议无关）。
type RunwayCreateRequest struct {
	Model           string
	Prompt          string
	DurationSeconds int
	Ratio           string             // 如 "16:9" / "9:16" / "adaptive"
	Resolution      string             // 如 "720p" / "1080p" / "4k"，空为模型默认
	ImageURL        string             // 图生视频的首帧 URL（向后兼容保留）
	ImageDataURL    string             // 图生视频的首帧 data URL（向后兼容保留）
	EndFrameURL     string             `json:",omitempty"` // 首尾帧模式的尾帧 URL
	EndFrameDataURL string             `json:",omitempty"` // 首尾帧模式的尾帧 data URL
	ReferenceImages []RunwayImageInput `json:",omitempty"` // 多图参考列表（严格保序，对应 @图片1/@Image 1...）
	Seed            *int64
	GenerateAudio   *bool  `json:",omitempty"`
	OutputFormat    string `json:",omitempty"`
	FPS             *int   `json:",omitempty"`
	HDR             *bool  `json:",omitempty"`
}

// HasFirstFrame 报告请求是否提供首帧图。
func (r RunwayCreateRequest) HasFirstFrame() bool {
	return strings.TrimSpace(r.ImageURL) != "" || strings.TrimSpace(r.ImageDataURL) != ""
}

// HasEndFrame 报告请求是否提供尾帧图。
func (r RunwayCreateRequest) HasEndFrame() bool {
	return strings.TrimSpace(r.EndFrameURL) != "" || strings.TrimSpace(r.EndFrameDataURL) != ""
}

// HasKeyframes 报告请求是否提供首帧或尾帧。
func (r RunwayCreateRequest) HasKeyframes() bool {
	return r.HasFirstFrame() || r.HasEndFrame()
}

// HasReferenceImages 报告请求是否提供多图参考。
func (r RunwayCreateRequest) HasReferenceImages() bool {
	return len(r.ReferenceImages) > 0
}

// HasAnyInputImage 报告请求是否携带任意输入图片（首帧、尾帧或多图参考）。
func (r RunwayCreateRequest) HasAnyInputImage() bool {
	return r.HasKeyframes() || r.HasReferenceImages()
}

// FirstFrameInput 返回归一化后的首帧输入。
func (r RunwayCreateRequest) FirstFrameInput() RunwayImageInput {
	return RunwayImageInput{
		URL:     strings.TrimSpace(r.ImageURL),
		DataURL: strings.TrimSpace(r.ImageDataURL),
	}
}

// EndFrameInput 返回归一化后的尾帧输入。
func (r RunwayCreateRequest) EndFrameInput() RunwayImageInput {
	return RunwayImageInput{
		URL:     strings.TrimSpace(r.EndFrameURL),
		DataURL: strings.TrimSpace(r.EndFrameDataURL),
	}
}

// InputImageURLs 返回所有非空的图片 URL（不含 data URL），用于内容审核与路由元信息。
func (r RunwayCreateRequest) InputImageURLs() []string {
	urls := make([]string, 0, 2+len(r.ReferenceImages))
	if u := strings.TrimSpace(r.ImageURL); u != "" {
		urls = append(urls, u)
	}
	if u := strings.TrimSpace(r.EndFrameURL); u != "" {
		urls = append(urls, u)
	}
	for _, ref := range r.ReferenceImages {
		if u := strings.TrimSpace(ref.URL); u != "" {
			urls = append(urls, u)
		}
	}
	return urls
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
	Upstream    HTTPUpstream
	ProxyURL    string
	AccountID   int64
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
var defaultRunwayAdapter RunwayWebAdapter = NewWebRunwayAdapter()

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
// 接受 prompt_text 与 prompt 两种提示词字段名；image / image_url / prompt_image 接受 URL 或 data URL。
func ParseRunwayRequest(body []byte) (RunwayCreateRequest, error) {
	var req RunwayCreateRequest
	if !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return req, fmt.Errorf("request body must be a JSON object")
	}
	model := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	if model == "" {
		return req, fmt.Errorf("model is required")
	}
	spec, ok := LookupRunwayModelSpec(model)
	if !ok {
		return req, fmt.Errorf("unsupported runway model: %s", model)
	}
	prompt := strings.TrimSpace(gjson.GetBytes(body, "prompt_text").String())
	if prompt == "" {
		prompt = strings.TrimSpace(gjson.GetBytes(body, "prompt").String())
	}
	if prompt == "" {
		return req, fmt.Errorf("prompt_text is required")
	}
	durationValue := gjson.GetBytes(body, "duration")
	if !durationValue.Exists() {
		durationValue = gjson.GetBytes(body, "duration_seconds")
	}
	if !durationValue.Exists() {
		durationValue = gjson.GetBytes(body, "seconds")
	}
	duration := 0
	if durationValue.Exists() && durationValue.Type != gjson.Null {
		switch durationValue.Type {
		case gjson.Number:
			if durationValue.Float() != float64(durationValue.Int()) {
				return req, fmt.Errorf("duration must be an integer")
			}
			duration = int(durationValue.Int())
		case gjson.String:
			trimmed := strings.TrimSuffix(strings.TrimSpace(durationValue.String()), "s")
			parsedDur, convErr := strconv.Atoi(strings.TrimSpace(trimmed))
			if convErr != nil {
				return req, fmt.Errorf("duration must be an integer")
			}
			duration = parsedDur
		default:
			return req, fmt.Errorf("duration must be an integer")
		}
		if duration <= 0 {
			return req, fmt.Errorf("%s duration must be between %d and %d seconds", spec.DisplayName, spec.MinDuration, spec.MaxDuration)
		}
	}

	req.Model = spec.ID
	req.Prompt = prompt
	req.DurationSeconds = duration
	req.Ratio = strings.TrimSpace(gjson.GetBytes(body, "ratio").String())
	if req.Ratio == "" {
		req.Ratio = strings.TrimSpace(gjson.GetBytes(body, "aspect_ratio").String())
	}
	req.Resolution = strings.TrimSpace(gjson.GetBytes(body, "resolution").String())
	if rawSize := strings.TrimSpace(gjson.GetBytes(body, "size").String()); rawSize != "" {
		parsedRes, parsedRatio := parseRunwaySizeHint(rawSize)
		if req.Resolution == "" && parsedRes != "" {
			req.Resolution = parsedRes
		}
		if req.Ratio == "" && parsedRatio != "" {
			req.Ratio = parsedRatio
		}
	}

	firstFrameRaw, err := extractRunwayImageField(body, "image", "image_url", "prompt_image", "input_reference", "first_frame_image", "first_frame", "start_frame", "startFrame", "promptImage")
	if err != nil {
		return RunwayCreateRequest{}, err
	}
	if firstFrameRaw != "" {
		ff := runwayImageInputFromRaw(firstFrameRaw, "")
		req.ImageURL = ff.URL
		req.ImageDataURL = ff.DataURL
	}

	endFrameRaw, err := extractRunwayImageField(body, "end_frame_image", "end_frame", "endFrameImage", "endFrame", "last_frame_image", "last_frame", "lastFrame")
	if err != nil {
		return RunwayCreateRequest{}, err
	}
	if endFrameRaw != "" {
		ef := runwayImageInputFromRaw(endFrameRaw, "")
		req.EndFrameURL = ef.URL
		req.EndFrameDataURL = ef.DataURL
	}

	if err := parseRunwayReferenceImagesField(body, &req); err != nil {
		return RunwayCreateRequest{}, err
	}

	if seed := gjson.GetBytes(body, "seed"); seed.Exists() && seed.Type != gjson.Null {
		var v int64
		switch seed.Type {
		case gjson.Number:
			if seed.Float() != float64(seed.Int()) {
				return RunwayCreateRequest{}, fmt.Errorf("seed must be a non-negative integer")
			}
			v = seed.Int()
		case gjson.String:
			parsedSeed, convErr := strconv.ParseInt(strings.TrimSpace(seed.String()), 10, 64)
			if convErr != nil {
				return RunwayCreateRequest{}, fmt.Errorf("seed must be a non-negative integer")
			}
			v = parsedSeed
		default:
			return RunwayCreateRequest{}, fmt.Errorf("seed must be a non-negative integer")
		}
		if v < 0 || v > math.MaxUint32 {
			return RunwayCreateRequest{}, fmt.Errorf("seed must be between 0 and %d", uint32(math.MaxUint32))
		}
		req.Seed = &v
	}
	audio := gjson.GetBytes(body, "generate_audio")
	if !audio.Exists() {
		audio = gjson.GetBytes(body, "audio")
	}
	if audio.Exists() && audio.Type != gjson.Null {
		if audio.Type != gjson.True && audio.Type != gjson.False {
			return RunwayCreateRequest{}, fmt.Errorf("generate_audio must be a boolean")
		}
		enabled := audio.Bool()
		req.GenerateAudio = &enabled
	}
	if format := gjson.GetBytes(body, "output_format"); format.Exists() && format.Type != gjson.Null {
		req.OutputFormat = strings.ToLower(strings.TrimSpace(format.String()))
		if format.Type != gjson.String || req.OutputFormat == "" {
			return RunwayCreateRequest{}, fmt.Errorf("output_format must be mp4 or mov")
		}
	}
	if fps := gjson.GetBytes(body, "fps"); fps.Exists() && fps.Type != gjson.Null {
		if fps.Type != gjson.Number || fps.Float() != float64(fps.Int()) {
			return RunwayCreateRequest{}, fmt.Errorf("fps must be an integer")
		}
		v := int(fps.Int())
		req.FPS = &v
	}
	if hdr := gjson.GetBytes(body, "hdr"); hdr.Exists() && hdr.Type != gjson.Null {
		if hdr.Type != gjson.True && hdr.Type != gjson.False {
			return RunwayCreateRequest{}, fmt.Errorf("hdr must be a boolean")
		}
		v := hdr.Bool()
		req.HDR = &v
	}

	if spec.ID == RunwayModelSeedance25 {
		for _, field := range []string{
			"reference_videos", "reference_audio",
			"referenceVideos", "referenceAudio",
			"promptVideo", "source_video", "mode", "draft",
		} {
			value := gjson.GetBytes(body, field)
			if !value.Exists() || value.Type == gjson.Null || (value.IsArray() && len(value.Array()) == 0) {
				continue
			}
			return RunwayCreateRequest{}, fmt.Errorf("Seedance 2.5 field %s is not supported by this endpoint", field)
		}
	}

	if _, err := ValidateRunwayCreateRequest(&req); err != nil {
		return RunwayCreateRequest{}, err
	}
	return req, nil
}

// extractRunwayImageValue 从字符串或常见图片对象中提取 URL / data URL。
func extractRunwayImageValue(val gjson.Result) (string, bool) {
	if !val.Exists() || val.Type == gjson.Null {
		return "", false
	}
	if val.Type == gjson.String {
		s := strings.TrimSpace(val.String())
		if s == "" {
			return "", false
		}
		return normalizePossibleRawBase64Image(s), true
	}
	if val.IsObject() {
		for _, key := range []string{"url", "data_url", "image_url", "image", "prompt_image"} {
			child := val.Get(key)
			if !child.Exists() || child.Type == gjson.Null {
				continue
			}
			if child.Type == gjson.String {
				if s := strings.TrimSpace(child.String()); s != "" {
					return s, true
				}
			} else if child.IsObject() {
				if nested := strings.TrimSpace(child.Get("url").String()); nested != "" {
					return nested, true
				}
			}
		}
	}
	return "", false
}

func extractRunwayImageField(body []byte, fields ...string) (string, error) {
	for _, field := range fields {
		val := gjson.GetBytes(body, field)
		if !val.Exists() || val.Type == gjson.Null {
			continue
		}
		if val.Type == gjson.String && strings.TrimSpace(val.String()) == "" {
			continue
		}
		if raw, ok := extractRunwayImageValue(val); ok {
			return raw, nil
		}
		return "", fmt.Errorf("%s must be a non-empty image URL, data URL, or object with url", field)
	}
	return "", nil
}

func parseRunwayReferenceImagesField(body []byte, req *RunwayCreateRequest) error {
	for _, field := range []string{"reference_images", "referenceImages", "references", "images"} {
		val := gjson.GetBytes(body, field)
		if !val.Exists() || val.Type == gjson.Null {
			continue
		}
		if !val.IsArray() {
			return fmt.Errorf("%s must be an array of image URLs, data URLs, or image objects", field)
		}
		items := val.Array()
		if len(items) == 0 {
			continue
		}
		for i, item := range items {
			raw, ok := extractRunwayImageValue(item)
			if !ok {
				return fmt.Errorf("%s[%d] must contain a valid image URL or data URL", field, i)
			}
			var itemType, tag string
			if item.IsObject() {
				itemType = strings.ToLower(strings.TrimSpace(item.Get("type").String()))
				if itemType == "" {
					itemType = strings.ToLower(strings.TrimSpace(item.Get("role").String()))
				}
				tag = strings.TrimSpace(item.Get("tag").String())
			}
			img := runwayImageInputFromRaw(raw, tag)
			switch itemType {
			case "", "reference", "reference_image", "image", "image_url", "input_image":
				req.ReferenceImages = append(req.ReferenceImages, img)
			case "first_frame", "start_frame":
				if req.HasFirstFrame() {
					return fmt.Errorf("at most one first_frame image is allowed")
				}
				req.ImageURL = img.URL
				req.ImageDataURL = img.DataURL
			case "end_frame", "last_frame":
				if req.HasEndFrame() {
					return fmt.Errorf("at most one end_frame image is allowed")
				}
				req.EndFrameURL = img.URL
				req.EndFrameDataURL = img.DataURL
			default:
				return fmt.Errorf("%s[%d] has unsupported type %q (expected first_frame, end_frame, or reference)", field, i, itemType)
			}
		}
		return nil
	}
	return nil
}

// RunwaySessionFromAccount 从 sub2api 账号凭据构造登录态。
// 凭据键：access_token（网站 Bearer JWT）、workspace_id、team_id。
// 持久化方式沿用现有账号凭据系统；不要记录 token 或完整请求体。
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
	result := &OpenAIForwardResult{}
	defer func() { result.Duration = time.Since(started) }()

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
		result.VideoResolution = req.Resolution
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

// parseRunwaySizeHint translates OpenAI Videos-style pixel strings (e.g. "1280x720",
// "720x1280", "1920x1080") or resolution tokens ("720p", "1080p", "4k") into a
// normalized Runway resolution and aspect ratio hint.
func parseRunwaySizeHint(raw string) (resolution, ratio string) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", ""
	}
	// Already a standard resolution token like 360p / 480p / 720p / 1080p / 4k
	if strings.HasSuffix(s, "p") || s == "4k" || s == "2k" || s == "540p" {
		return s, ""
	}
	sep := "x"
	if strings.Contains(s, ":") {
		return "", s
	}
	// Support both OpenAI/LTX "1280x720" and Alibaba DashScope "1280*720" separators.
	if strings.Contains(s, "*") {
		sep = "*"
	}
	if !strings.Contains(s, sep) {
		return "", ""
	}
	parts := strings.SplitN(s, sep, 2)
	w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || w <= 0 || h <= 0 {
		return "", ""
	}
	shortSide := w
	if h < shortSide {
		shortSide = h
	}
	switch {
	case shortSide >= 2000:
		resolution = "4k"
	case shortSide >= 1000:
		resolution = "1080p"
	case shortSide >= 680:
		resolution = "720p"
	case shortSide >= 500:
		resolution = "540p"
	case shortSide >= 420:
		resolution = "480p"
	default:
		resolution = "360p"
	}
	if w == h {
		ratio = "1:1"
	} else {
		ar := float64(w) / float64(h)
		switch {
		case ar >= 2.0:
			ratio = "21:9"
		case ar >= 1.5:
			ratio = "16:9"
		case ar > 1.1:
			ratio = "4:3"
		case ar >= 0.7:
			ratio = "3:4"
		default:
			ratio = "9:16"
		}
	}
	return resolution, ratio
}
