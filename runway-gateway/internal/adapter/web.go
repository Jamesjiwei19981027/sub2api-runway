// Package adapter 的真实实现：WebAdapter（Seedance 2.5 文生，M0 HAR 实测口径）。
//
// 只支持模型 seedance-2-5；其他模型调用即返回明确错误（fail-closed），
// 绝不猜接口。CreateTask 只建任务不轮询；轮询由调用方经 GetTask 做。
// DeleteTask：HAR 未确认删除端点，明确返回未支持错误，绝不猜测端点。
//
// 合规节流：同一实例并发 ≤1（全方法共用一把互斥锁）；两次创建之间
// 至少间隔 30 秒（CreateTask 内按需等待，context 取消即返回）；
// 任何错误 0 次重试，尤其 401/403 立即返回；HTTP 超时 30 秒。
//
// 凭据：Session 的 AccessToken / TeamID 只从环境变量/配置注入；
// 代码与测试里只用 "test-token" 占位符，绝不写任何真实 token 值；
// 错误信息里绝不回显 token 或完整上游响应体（只记 HTTP 状态码与方法路径）。
package adapter

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ErrDeleteUnsupported 表示 HAR 未确认删除端点，删除不被支持。
var ErrDeleteUnsupported = errors.New("runway web adapter: task deletion is not supported: M0 HAR did not confirm a delete endpoint")

// ErrUnsupportedModel 表示 WebAdapter 不支持该模型（只支持 seedance-2-5）。
var ErrUnsupportedModel = errors.New("runway web adapter: only model seedance-2-5 is supported")

const (
	defaultBaseURL        = "https://api.runwayml.com"
	defaultHTTPTimeout    = 30 * time.Second
	defaultCreateInterval = 30 * time.Second
	webOrigin             = "https://app.runwayml.com"
	webReferer            = "https://app.runwayml.com/"
	// Chrome 桌面版 User-Agent（固定值；网站侧按浏览器 UA 校验）。
	webUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

// WebAdapter 是真实网站接口的 transport 实现（Seedance 2.5 文生）。
type WebAdapter struct {
	httpClient *http.Client
	baseURL    string

	// clientID / vsSessionID：构造时各生成一个 UUID，整个实例复用。
	clientID    string
	vsSessionID string
	createMu    sync.Mutex // 串行化同一实例的全部上游调用（并发 ≤1）
	lastCreate  time.Time  // 上一次 POST /v1/tasks 的时刻
	createGap   time.Duration
}

// NewWebAdapter 构造 WebAdapter。httpClient 为 nil 时用 30 秒超时的默认
// client；baseURL 为空时用 https://api.runwayml.com（测试可传入 httptest 地址）。
func NewWebAdapter(httpClient *http.Client, baseURL string) *WebAdapter {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &WebAdapter{
		httpClient:  httpClient,
		baseURL:     strings.TrimRight(baseURL, "/"),
		clientID:    newUUID(),
		vsSessionID: newUUID(),
		createGap:   defaultCreateInterval,
	}
}

// newUUID 生成一个随机的 v4 UUID（crypto/rand，无外部依赖）。
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand 失败是不可恢复的运行环境问题，直接 panic 比静默复用强。
		panic(fmt.Sprintf("runway web adapter: crypto/rand failed: %v", err))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (a *WebAdapter) teamID(session Session) (string, error) {
	teamID := strings.TrimSpace(session.TeamID)
	if teamID == "" {
		teamID = strings.TrimSpace(session.WorkspaceID)
	}
	if teamID == "" {
		return "", errors.New("runway web adapter: team id is not configured")
	}
	return teamID, nil
}

func (a *WebAdapter) checkSession(session Session) (string, error) {
	if strings.TrimSpace(session.AccessToken) == "" {
		return "", errors.New("runway web adapter: access token is not configured")
	}
	return a.teamID(session)
}

// newRequest 建一个带固定请求头的上游请求。
// 注意：不带 x-runway-source-application-version（旧 buildHash 已过期）。
func (a *WebAdapter) newRequest(ctx context.Context, session Session, teamID, method, path string, body any) (*http.Request, error) {
	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("runway web adapter: marshal request body: %w", err)
		}
		rdr = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, rdr)
	if err != nil {
		return nil, fmt.Errorf("runway web adapter: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+session.AccessToken)
	req.Header.Set("Origin", webOrigin)
	req.Header.Set("Referer", webReferer)
	req.Header.Set("User-Agent", webUserAgent)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("x-runway-workspace", teamID)
	req.Header.Set("x-runway-source-application", "web")
	req.Header.Set("x-runway-client-id", a.clientID)
	req.Header.Set("x-runway-vs-session-id", a.vsSessionID)
	return req, nil
}

// doJSON 只发一次请求（0 次重试），2xx 才解码到 out；
// 非 2xx 立即返回只含状态码与方法路径的错误，不回显响应体、不回显 token。
func (a *WebAdapter) doJSON(ctx context.Context, session Session, teamID, method, path string, body any, out any) error {
	req, err := a.newRequest(ctx, session, teamID, method, path, body)
	if err != nil {
		return err
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("runway web adapter: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// 只读弃响应体：错误信息绝不带上游响应体内容。
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("runway web adapter: %s %s: upstream returned HTTP %d", method, path, resp.StatusCode)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("runway web adapter: %s %s: decode response: %w", method, path, err)
	}
	return nil
}

type sessionResponse struct {
	ID      string `json:"id"`
	Session *struct {
		ID string `json:"id"`
	} `json:"session"`
}

type assetGroupResponse struct {
	AssetGroupID string `json:"assetGroupId"`
	ID           string `json:"id"`
	AssetGroup   *struct {
		ID string `json:"id"`
	} `json:"assetGroup"`
}

// assetGroupID 返回 assetGroup 的 id：真实响应为 {"assetGroup": {"id": ...}} 嵌套形态
//（M0 HAR 实测），同时兼容平铺的 assetGroupId / id。
func (r *assetGroupResponse) assetGroupID() string {
	if r.AssetGroup != nil && r.AssetGroup.ID != "" {
		return r.AssetGroup.ID
	}
	if r.AssetGroupID != "" {
		return r.AssetGroupID
	}
	return r.ID
}

type taskInner struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	TaskType string `json:"taskType"`
	Options  *struct {
		Duration int `json:"duration"`
	} `json:"options"`
	Error     json.RawMessage `json:"error"`
	Artifacts []struct {
		URL string `json:"url"`
	} `json:"artifacts"`
}

type taskResponse struct {
	Task *taskInner `json:"task"`
	taskInner
}

// payload 返回任务体：真实响应为 {"task": {...}} 嵌套形态（M0 HAR 实测），
// 同时兼容平铺形态。
func (r *taskResponse) payload() *taskInner {
	if r.Task != nil {
		return r.Task
	}
	return &r.taskInner
}

// mapStatus 把网站侧状态映射为网关状态；未列出的状态明确报错（fail-closed）。
func mapStatus(upstream string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(upstream)) {
	case "PENDING":
		return "queued", nil
	case "RUNNING":
		return "running", nil
	case "SUCCEEDED":
		return "succeeded", nil
	case "FAILED":
		return "failed", nil
	case "CANCELED", "CANCELLED":
		return "cancelled", nil
	default:
		return "", fmt.Errorf("runway web adapter: unknown upstream task status %q", upstream)
	}
}

// failureReason 从 task.error 取可读原因：字符串原样（截断），对象则给通用文案。
func failureReason(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if len(s) > 200 {
			s = s[:200]
		}
		return s
	}
	return "upstream task failed"
}

// CreateTask 只建任务不轮询，返回 queued 任务。
func (a *WebAdapter) CreateTask(ctx context.Context, session Session, req CreateRequest) (Task, error) {
	if strings.ToLower(strings.TrimSpace(req.Model)) != "seedance-2-5" {
		return Task{}, fmt.Errorf("%w: %q", ErrUnsupportedModel, req.Model)
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return Task{}, errors.New("runway web adapter: prompt_text is required")
	}
	if req.DurationSeconds < 2 || req.DurationSeconds > 10 {
		return Task{}, errors.New("runway web adapter: duration must be between 2 and 10 seconds")
	}
	if req.ImageURL != "" || req.ImageDataURL != "" {
		// 图生（referenceImages）的请求结构未经 M0 实测确认，拒绝而非猜测。
		return Task{}, errors.New("runway web adapter: image-to-video is not supported: referenceImages structure is not confirmed by M0 capture")
	}
	resolution := strings.ToLower(strings.TrimSpace(req.Resolution))
	if resolution == "" {
		resolution = "720p"
	}
	if CreditsForResolution(req.Model, req.DurationSeconds, resolution) < 0 {
		return Task{}, fmt.Errorf("runway web adapter: unsupported resolution %q", req.Resolution)
	}
	ratio := strings.TrimSpace(req.Ratio)
	if ratio == "" {
		ratio = "16:9"
	}
	teamID, err := a.checkSession(session)
	if err != nil {
		return Task{}, err
	}

	a.createMu.Lock()
	defer a.createMu.Unlock()

	// 创建间隔 ≥30 秒：按需等到满间隔；context 取消即返回。
	if !a.lastCreate.IsZero() {
		if wait := a.createGap - time.Since(a.lastCreate); wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return Task{}, ctx.Err()
			case <-timer.C:
			}
		}
	}

	// 1. 建会话：POST /v1/sessions {asTeamId, taskIds: []}
	var sess sessionResponse
	if err := a.doJSON(ctx, session, teamID, http.MethodPost, "/v1/sessions",
		map[string]any{"asTeamId": teamID, "taskIds": []string{}}, &sess); err != nil {
		return Task{}, err
	}
	sessionID := sess.ID
	if sessionID == "" && sess.Session != nil {
		sessionID = sess.Session.ID
	}
	if sessionID == "" {
		return Task{}, errors.New("runway web adapter: upstream session response has no id")
	}

	// 2. 建 assetGroup：POST /v1/sessions/{id}/assetGroup
	var ag assetGroupResponse
	if err := a.doJSON(ctx, session, teamID, http.MethodPost,
		"/v1/sessions/"+url.PathEscape(sessionID)+"/assetGroup", nil, &ag); err != nil {
		return Task{}, err
	}
	assetGroupID := ag.assetGroupID()
	if assetGroupID == "" {
		return Task{}, errors.New("runway web adapter: upstream assetGroup response has no id")
	}

	// 3. 建任务：POST /v1/tasks（创建时刻记 lastCreate，用于 30 秒间隔）。
	a.lastCreate = time.Now()
	var created taskResponse
	taskBody := map[string]any{
		"taskType": "seedance_2_5",
		"options": map[string]any{
			"name":           "Seedance 2_5 - " + req.Prompt,
			"textPrompt":     req.Prompt,
			"duration":       req.DurationSeconds,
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
	}
	if err := a.doJSON(ctx, session, teamID, http.MethodPost, "/v1/tasks", taskBody, &created); err != nil {
		return Task{}, err
	}
	if created.payload().ID == "" {
		return Task{}, errors.New("runway web adapter: upstream task response has no id")
	}
	status, err := mapStatus(created.payload().Status)
	if err != nil {
		return Task{}, err
	}
	return Task{ID: created.payload().ID, Status: status, Model: req.Model, DurationSeconds: req.DurationSeconds}, nil
}

// GetTask 查询任务状态并映射；SUCCEEDED 时取 artifacts[0].url（带 _jwt 签名，须现取）。
func (a *WebAdapter) GetTask(ctx context.Context, session Session, taskID string) (Task, error) {
	if strings.TrimSpace(taskID) == "" {
		return Task{}, errors.New("runway web adapter: task id is required")
	}
	teamID, err := a.checkSession(session)
	if err != nil {
		return Task{}, err
	}
	a.createMu.Lock()
	defer a.createMu.Unlock()

	var tr taskResponse
	path := "/v1/tasks/" + url.PathEscape(taskID) + "?asTeamId=" + url.QueryEscape(teamID)
	if err := a.doJSON(ctx, session, teamID, http.MethodGet, path, nil, &tr); err != nil {
		return Task{}, err
	}
	status, err := mapStatus(tr.payload().Status)
	if err != nil {
		return Task{}, err
	}
	task := Task{ID: tr.payload().ID, Status: status, Model: "seedance-2-5", DurationSeconds: 0}
	if task.ID == "" {
		task.ID = taskID
	}
	if tr.payload().Options != nil {
		task.DurationSeconds = tr.payload().Options.Duration
	}
	if status == "succeeded" {
		if len(tr.payload().Artifacts) == 0 || tr.payload().Artifacts[0].URL == "" {
			return Task{}, errors.New("runway web adapter: succeeded task has no artifact url")
		}
		task.VideoURL = tr.payload().Artifacts[0].URL
	}
	if status == "failed" {
		task.FailureReason = failureReason(tr.payload().Error)
	}
	return task, nil
}

// DeleteTask：HAR 未确认删除端点，明确返回未支持错误，绝不猜测端点、不发请求。
func (a *WebAdapter) DeleteTask(ctx context.Context, session Session, taskID string) error {
	return ErrDeleteUnsupported
}

// GetCredits 调 GET /v1/profile/features，余额 = permitted.numPlanCredits - used.numPlanCredits。
func (a *WebAdapter) GetCredits(ctx context.Context, session Session) (int, error) {
	teamID, err := a.checkSession(session)
	if err != nil {
		return -1, err
	}
	a.createMu.Lock()
	defer a.createMu.Unlock()

	var features struct {
		Features *struct {
			Permitted *struct {
				NumPlanCredits int `json:"numPlanCredits"`
			} `json:"permitted"`
			Used *struct {
				NumPlanCredits int `json:"numPlanCredits"`
			} `json:"used"`
		} `json:"features"`
	}
	path := "/v1/profile/features?asTeamId=" + url.QueryEscape(teamID)
	if err := a.doJSON(ctx, session, teamID, http.MethodGet, path, nil, &features); err != nil {
		return -1, err
	}
	if features.Features == nil || features.Features.Permitted == nil || features.Features.Used == nil {
		return -1, errors.New("runway web adapter: profile/features response is missing numPlanCredits")
	}
	remaining := features.Features.Permitted.NumPlanCredits - features.Features.Used.NumPlanCredits
	if remaining < 0 {
		remaining = 0
	}
	return remaining, nil
}
