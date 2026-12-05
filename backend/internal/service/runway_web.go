// WebRunwayAdapter：Runway 网站订阅的真实 HTTP Adapter（M1）。
//
// 只支持 Seedance 2.5（模型 seedance-2-5），其他模型明确拒绝（fail-closed）。
// 接口与鉴权均以 M0 动态抓包为准（~/workspace/runway-sub2api/
// M0-seedance-har-analysis.md，2026-12-05）：
//   - host https://api.runwayml.com，鉴权 Authorization: Bearer <JWT>，无 Cookie；
//     JWT 的 id 即 team id，与 asTeamId / x-runway-workspace 同值；
//   - 创建：POST /v1/sessions → POST /v1/sessions/{id}/assetGroup →
//     POST /v1/tasks（taskType "seedance_2_5"），只建任务、不轮询；
//   - 状态：GET /v1/tasks/{id}?asTeamId=，PENDING→RUNNING→SUCCEEDED，
//     成功后 artifacts[0].url 为成品；
//   - 余额：GET /v1/profile/features?asTeamId=，剩余 =
//     features.permitted.numPlanCredits - features.used.numPlanCredits。
//
// 注入方式：fork 内没有 Seedance 式的接线点可仿——Seedance 是原生 HTTP
// 转发、无 adapter 注入，也不存在 SetSeedanceAdapter；启动代码里也没有
// 调用 SetRunwayAdapter 的现成位置。因此本文件只提供 SetRunwayAdapter
// 注入：启动代码在拿到真实 Runway 会话配置后调用
// service.SetRunwayAdapter(service.NewWebRunwayAdapter())；未注入时默认
// 仍为 UnverifiedRunwayAdapter（fail-closed）。不新增配置键或环境变量名。
//
// 合规（与独立网关同规）：
//   - 请求头：Authorization Bearer、Origin/Referer 为 app.runwayml.com、
//     x-runway-workspace=team id、x-runway-source-application=web；
//     x-runway-client-id 与 x-runway-vs-session-id 各生成一个 UUID、
//     实例内复用；不带 source-application-version；
//   - 单账号并发 ≤1（全 Adapter 共用一把锁）；创建间隔 ≥30 秒
//     （CreateTask 内按需等待，可被 ctx 取消）；
//   - 任何错误 0 次重试（尤其 401/403）；HTTP 超时 30 秒；
//   - 凭据只从 RunwaySession（access_token/team_id）取；错误里绝不回显
//     token，不记录 token 与完整请求体；
//   - DeleteTask：HAR 未确认删除端点，返回明确的未支持错误，绝不猜测端点；
//   - 图生（image_to_video）：M0 未确认 referenceImages 结构，明确拒绝，
//     绝不猜测字段。
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

// runwayWebAPIBaseURL 是 Runway 网站内部接口 host（M0 实核）。
const runwayWebAPIBaseURL = "https://api.runwayml.com"

// WebRunwayAdapter 是 RunwayWebAdapter 的真实实现（仅 Seedance 2.5）。
type WebRunwayAdapter struct {
	client *http.Client
	// baseURL 仅供测试用 httptest 覆盖；生产恒为 runwayWebAPIBaseURL。
	baseURL string
	// clientID / vsSessionID：实例内复用的两个 UUID（M0 实核为 UUID 形态）。
	clientID    string
	vsSessionID string

	mu sync.Mutex
	// lastCreate 是上一次 POST /v1/tasks 发出的时刻，用于 ≥30 秒创建间隔。
	lastCreate time.Time
	// createInterval 默认 30 秒；测试可改为 0 以跳过等待。
	createInterval time.Duration
}

// NewWebRunwayAdapter 构造真实 Adapter（默认 30 秒 HTTP 超时）。
func NewWebRunwayAdapter() *WebRunwayAdapter {
	return &WebRunwayAdapter{
		client:         &http.Client{Timeout: 30 * time.Second},
		baseURL:        runwayWebAPIBaseURL,
		clientID:       uuid.NewString(),
		vsSessionID:    uuid.NewString(),
		createInterval: 30 * time.Second,
	}
}

// ErrRunwayWebUnsupported 表示请求超出了 M0 已实核的范围（模型/图生/删除）。
var ErrRunwayWebUnsupported = errors.New("runway web adapter: unsupported operation")

// runwayWebTeamID 取 team id：TeamID 优先，WorkspaceID 兜底；二者皆空报错。
func runwayWebTeamID(session RunwaySession) (string, error) {
	teamID := strings.TrimSpace(session.TeamID)
	if teamID == "" {
		teamID = strings.TrimSpace(session.WorkspaceID)
	}
	if teamID == "" {
		return "", fmt.Errorf("runway web adapter: missing team id")
	}
	return teamID, nil
}

// mapRunwayWebStatus 把上游状态词映射为网关状态词；未知状态报错（fail-closed）。
func mapRunwayWebStatus(upstream string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(upstream)) {
	case "PENDING":
		return "queued", nil
	case "RUNNING":
		return "running", nil
	case "SUCCEEDED":
		return "succeeded", nil
	case "FAILED":
		return "failed", nil
	case "CANCELED":
		return "cancelled", nil
	default:
		return "", fmt.Errorf("runway web adapter: unknown task status %q", upstream)
	}
}

// do 发一次上游请求：0 次重试；非 2xx 只报方法、路径与状态码，
// 绝不回显 token、请求体与响应体。
func (a *WebRunwayAdapter) do(ctx context.Context, session RunwaySession, teamID, method, path string, body any) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("runway web adapter: marshal request: %w", err)
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("runway web adapter: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(session.AccessToken))
	req.Header.Set("Origin", "https://app.runwayml.com")
	req.Header.Set("Referer", "https://app.runwayml.com/")
	req.Header.Set("x-runway-workspace", teamID)
	req.Header.Set("x-runway-source-application", "web")
	req.Header.Set("x-runway-client-id", a.clientID)
	req.Header.Set("x-runway-vs-session-id", a.vsSessionID)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("runway web adapter: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("runway web adapter: %s %s: read response: %w", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("runway web adapter: %s %s returned HTTP %d", method, path, resp.StatusCode)
	}
	return respBody, nil
}

// sleepCtx 按需等待，可被 ctx 取消。
func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// CreateTask 只建任务、不轮询：建会话 → 建 assetGroup → POST /v1/tasks。
func (a *WebRunwayAdapter) CreateTask(ctx context.Context, session RunwaySession, req RunwayCreateRequest) (RunwayTask, error) {
	if !strings.EqualFold(strings.TrimSpace(req.Model), RunwayModelSeedance25) {
		return RunwayTask{}, fmt.Errorf("%w: model %q (only seedance-2-5 is verified by M0)", ErrRunwayWebUnsupported, strings.TrimSpace(req.Model))
	}
	if strings.TrimSpace(req.ImageURL) != "" || strings.TrimSpace(req.ImageDataURL) != "" {
		return RunwayTask{}, fmt.Errorf("%w: image-to-video is not verified by M0 capture (referenceImages unconfirmed)", ErrRunwayWebUnsupported)
	}
	if strings.TrimSpace(session.AccessToken) == "" {
		return RunwayTask{}, fmt.Errorf("runway web adapter: missing access_token")
	}
	teamID, err := runwayWebTeamID(session)
	if err != nil {
		return RunwayTask{}, err
	}
	duration := req.DurationSeconds
	if duration == 0 {
		duration = 5
	}
	if duration < 2 || duration > 10 {
		return RunwayTask{}, fmt.Errorf("runway web adapter: duration must be between 2 and 10 seconds")
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return RunwayTask{}, fmt.Errorf("runway web adapter: prompt is required")
	}
	ratio := strings.TrimSpace(req.Ratio)
	if ratio == "" {
		ratio = "16:9"
	}
	resolution := strings.TrimSpace(req.Resolution)
	if resolution == "" {
		resolution = "720p"
	}

	// 单账号并发 ≤1：整个创建序列持同一把锁。
	a.mu.Lock()
	defer a.mu.Unlock()

	// 创建间隔 ≥30 秒：按需等待。
	if !a.lastCreate.IsZero() {
		if wait := time.Until(a.lastCreate.Add(a.createInterval)); wait > 0 {
			if err := sleepCtx(ctx, wait); err != nil {
				return RunwayTask{}, err
			}
		}
	}

	// 1. 建会话。
	sessionBody, err := a.do(ctx, session, teamID, http.MethodPost, "/v1/sessions", map[string]any{
		"asTeamId": teamID,
		"taskIds":  []string{},
	})
	if err != nil {
		return RunwayTask{}, err
	}
	sessionID := strings.TrimSpace(gjson.GetBytes(sessionBody, "session.id").String())
	if sessionID == "" {
		sessionID = strings.TrimSpace(gjson.GetBytes(sessionBody, "id").String())
	}
	if sessionID == "" {
		return RunwayTask{}, fmt.Errorf("runway web adapter: create session response missing id")
	}

	// 2. 建 assetGroup。
	assetBody, err := a.do(ctx, session, teamID, http.MethodPost, "/v1/sessions/"+url.PathEscape(sessionID)+"/assetGroup", nil)
	if err != nil {
		return RunwayTask{}, err
	}
	assetGroupID := strings.TrimSpace(gjson.GetBytes(assetBody, "assetGroup.id").String())
	if assetGroupID == "" {
		assetGroupID = strings.TrimSpace(gjson.GetBytes(assetBody, "assetGroupId").String())
	}
	if assetGroupID == "" {
		assetGroupID = strings.TrimSpace(gjson.GetBytes(assetBody, "id").String())
	}
	if assetGroupID == "" {
		return RunwayTask{}, fmt.Errorf("runway web adapter: assetGroup response missing assetGroupId")
	}

	// 3. 建任务（创建间隔自此刻起算）。
	a.lastCreate = time.Now()
	taskBody, err := a.do(ctx, session, teamID, http.MethodPost, "/v1/tasks", map[string]any{
		"taskType": "seedance_2_5",
		"options": map[string]any{
			"name":           "Seedance 2_5 - " + prompt,
			"textPrompt":     prompt,
			"duration":       duration,
			"aspectRatio":    ratio,
			"resolution":     resolution,
			"generateAudio":  true,
			"output_format":  "mov",
			"exploreMode":    false,
			"creationSource": "tool-mode",
			"assetGroupId":   assetGroupID,
		},
		"asTeamId":  teamID,
		"sessionId": sessionID,
	})
	if err != nil {
		return RunwayTask{}, err
	}
	// 真实响应为 {"task": {...}} 嵌套形态（M0 HAR 实测），同时兼容平铺形态。
	taskPrefix := ""
	if gjson.GetBytes(taskBody, "task").Exists() {
		taskPrefix = "task."
	}
	taskID := strings.TrimSpace(gjson.GetBytes(taskBody, taskPrefix+"id").String())
	if taskID == "" {
		return RunwayTask{}, fmt.Errorf("runway web adapter: create task response missing id")
	}
	status, err := mapRunwayWebStatus(gjson.GetBytes(taskBody, taskPrefix+"status").String())
	if err != nil {
		return RunwayTask{}, err
	}
	taskDuration := int(gjson.GetBytes(taskBody, taskPrefix+"options.duration").Int())
	if taskDuration <= 0 {
		taskDuration = duration
	}
	return RunwayTask{
		ID:              taskID,
		Status:          status,
		Model:           RunwayModelSeedance25,
		DurationSeconds: taskDuration,
	}, nil
}

// GetTask 查询任务状态；SUCCEEDED 时取 artifacts[0].url 为成品。
func (a *WebRunwayAdapter) GetTask(ctx context.Context, session RunwaySession, taskID string) (RunwayTask, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return RunwayTask{}, fmt.Errorf("runway web adapter: task ID is required")
	}
	if strings.TrimSpace(session.AccessToken) == "" {
		return RunwayTask{}, fmt.Errorf("runway web adapter: missing access_token")
	}
	teamID, err := runwayWebTeamID(session)
	if err != nil {
		return RunwayTask{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	body, err := a.do(ctx, session, teamID, http.MethodGet, "/v1/tasks/"+url.PathEscape(taskID)+"?asTeamId="+url.QueryEscape(teamID), nil)
	if err != nil {
		return RunwayTask{}, err
	}
	// 真实响应为 {"task": {...}} 嵌套形态（M0 HAR 实测），同时兼容平铺形态。
	taskPrefix := ""
	if gjson.GetBytes(body, "task").Exists() {
		taskPrefix = "task."
	}
	status, err := mapRunwayWebStatus(gjson.GetBytes(body, taskPrefix+"status").String())
	if err != nil {
		return RunwayTask{}, err
	}
	task := RunwayTask{
		ID:              taskID,
		Status:          status,
		Model:           RunwayModelSeedance25,
		DurationSeconds: int(gjson.GetBytes(body, taskPrefix+"options.duration").Int()),
	}
	if status == "succeeded" {
		task.VideoURL = strings.TrimSpace(gjson.GetBytes(body, taskPrefix+"artifacts.0.url").String())
	}
	if status == "failed" {
		task.FailureReason = strings.TrimSpace(gjson.GetBytes(body, taskPrefix+"error").String())
		if task.FailureReason == "" {
			task.FailureReason = strings.TrimSpace(gjson.GetBytes(body, taskPrefix+"error.message").String())
		}
	}
	return task, nil
}

// DeleteTask：HAR 未确认删除端点，明确拒绝，绝不猜测端点。
func (a *WebRunwayAdapter) DeleteTask(ctx context.Context, session RunwaySession, taskID string) error {
	return fmt.Errorf("%w: delete endpoint is not confirmed by M0 packet capture", ErrRunwayWebUnsupported)
}

// GetCredits 返回 workspace 剩余 credits（permitted - used）。
func (a *WebRunwayAdapter) GetCredits(ctx context.Context, session RunwaySession) (int, error) {
	if strings.TrimSpace(session.AccessToken) == "" {
		return -1, fmt.Errorf("runway web adapter: missing access_token")
	}
	teamID, err := runwayWebTeamID(session)
	if err != nil {
		return -1, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	body, err := a.do(ctx, session, teamID, http.MethodGet, "/v1/profile/features?asTeamId="+url.QueryEscape(teamID), nil)
	if err != nil {
		return -1, err
	}
	permitted := gjson.GetBytes(body, "features.permitted.numPlanCredits")
	used := gjson.GetBytes(body, "features.used.numPlanCredits")
	if !permitted.Exists() || !used.Exists() {
		return -1, fmt.Errorf("runway web adapter: profile/features response missing plan credits")
	}
	return int(permitted.Int() - used.Int()), nil
}
