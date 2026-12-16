// WebRunwayAdapter：Runway 网站订阅的真实 HTTP Adapter（全量 41 个视频模型）。
//
// 接口、鉴权与全量模型 Schema 均以 api.runwayml.com 实测校验为准：
//   - host https://api.runwayml.com，鉴权 Authorization: Bearer <JWT>，无 Cookie；
//     JWT 的 id 即 team id，与 asTeamId / x-runway-workspace 同值；
//   - 图生上传（可选）：POST /v1/uploads?asTeamId= → PUT uploadUrl → POST /v1/uploads/{id}/complete?asTeamId=；
//   - 创建：POST /v1/sessions → POST /v1/sessions/{id}/assetGroup → POST /v1/tasks，只建任务、不轮询；
//   - 状态：GET /v1/tasks/{id}?asTeamId=，PENDING→RUNNING→SUCCEEDED，
//     成功后 artifacts[0].url 为成品；
//   - 余额：GET /v1/profile/features?asTeamId=，剩余 =
//     features.permitted.numPlanCredits - features.used.numPlanCredits。
//
// 合规与安全节流：
//   - 请求头：Authorization Bearer、Origin/Referer 为 app.runwayml.com、
//     x-runway-workspace=team id、x-runway-source-application=web；
//     x-runway-client-id 与 x-runway-vs-session-id 各生成一个 UUID、实例内复用；
//     不带 source-application-version；
//   - 单进程每 workspace 串行请求，创建间隔 ≥30 秒，忙时明确返回限流；
//   - 任何错误 0 次重试（尤其 401/403）；HTTP 超时 30 秒；
//   - 凭据只从 RunwaySession（access_token/team_id）取；错误里绝不回显 token、
//     请求体与上游响应体；
//   - DeleteTask：未确认删除端点，返回明确的未支持错误，绝不猜测端点。
package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

// runwayWebAPIBaseURL 是 Runway 网站内部接口 host。
const runwayWebAPIBaseURL = "https://api.runwayml.com"

const runwayMaxUploadImageBytes = 16 << 20 // 16 MiB

// WebRunwayAdapter 是 RunwayWebAdapter 的真实实现，支持全部已验证 Runway 视频模型。
type WebRunwayAdapter struct {
	client *http.Client
	// baseURL 仅供测试用 httptest 覆盖；生产恒为 runwayWebAPIBaseURL。
	baseURL string
	// clientID / vsSessionID：实例内复用的两个 UUID。
	clientID    string
	vsSessionID string

	mu          sync.Mutex
	children    sync.Map
	isWorkspace bool
	// lastCreate 是上一次 POST /v1/tasks 发出的时刻，用于 ≥30 秒创建间隔。
	lastCreate time.Time
	// createInterval 默认 30 秒；测试可改为 0 以跳过等待。
	createInterval time.Duration
	// allowLocalImageFetch 仅供单测使用 httptest 验证远端图片抓取与上传流程。
	allowLocalImageFetch bool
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

// ErrRunwayWebUnsupported 表示请求超出了已验证的范围（未知模型/不支持的操作/删除）。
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

// do 发一次上游请求：0 次重试；错误只记录阶段和状态码，
// 绝不回显 token、请求体与响应体。
func (a *WebRunwayAdapter) do(ctx context.Context, session RunwaySession, teamID, stage, method, path string, body any) ([]byte, error) {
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
	requestCtx, cancel := context.WithTimeout(req.Context(), 30*time.Second)
	defer cancel()
	req = req.WithContext(requestCtx)
	var resp *http.Response
	if session.Upstream != nil {
		resp, err = session.Upstream.Do(req, session.ProxyURL, session.AccountID, 1)
	} else {
		resp, err = a.client.Do(req)
	}
	if err != nil {
		return nil, &RunwayHTTPError{Stage: stage, Ambiguous: method == http.MethodPost && path == "/v1/tasks"}
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, &RunwayHTTPError{Stage: stage, Status: resp.StatusCode, Ambiguous: method == http.MethodPost && path == "/v1/tasks"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		policyViolation := false
		failureCategory := ""
		upstreamCode, upstreamMsg, insufficientCredits := extractRunwayUpstreamErrorSummary(resp.StatusCode, respBody)
		if resp.StatusCode == http.StatusBadRequest ||
			resp.StatusCode == http.StatusForbidden ||
			resp.StatusCode == http.StatusUnprocessableEntity ||
			resp.StatusCode == http.StatusUnavailableForLegalReasons {
			if IsUpstreamContentPolicyRejection(string(respBody)) {
				policyViolation = true
				insufficientCredits = false
				failureCategory = "content_policy_violation"
				upstreamCode = "content_policy_violation"
			}
		}
		if failureCategory == "" && upstreamCode != "" {
			failureCategory = upstreamCode
		}
		return nil, &RunwayHTTPError{
			Stage:               stage,
			Status:              resp.StatusCode,
			Ambiguous:           method == http.MethodPost && path == "/v1/tasks" && resp.StatusCode >= 500,
			PolicyViolation:     policyViolation,
			InsufficientCredits: insufficientCredits,
			FailureCategory:     failureCategory,
			UpstreamCode:        upstreamCode,
			UpstreamMessage:     upstreamMsg,
		}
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

// CreateTask 只建任务、不轮询：可选上传首尾帧/多图参考 → 建会话 → 建 assetGroup → POST /v1/tasks。
func (a *WebRunwayAdapter) CreateTask(ctx context.Context, session RunwaySession, req RunwayCreateRequest) (RunwayTask, error) {
	if !a.isWorkspace {
		return a.workspace(session).CreateTask(ctx, session, req)
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	if req.Prompt == "" {
		return RunwayTask{}, fmt.Errorf("runway web adapter: prompt is required")
	}
	spec, err := ValidateRunwayCreateRequest(&req)
	if err != nil {
		return RunwayTask{}, fmt.Errorf("%w: %v", ErrRunwayWebUnsupported, err)
	}
	hasImage := req.HasAnyInputImage()
	if hasImage && !spec.SupportsImageToVideo {
		return RunwayTask{}, fmt.Errorf("%w: %s does not support image-to-video", ErrRunwayWebUnsupported, spec.DisplayName)
	}
	if !hasImage && !spec.SupportsTextToVideo {
		return RunwayTask{}, fmt.Errorf("%w: %s requires an input image (image-to-video)", ErrRunwayWebUnsupported, spec.DisplayName)
	}
	if strings.TrimSpace(session.AccessToken) == "" {
		return RunwayTask{}, fmt.Errorf("runway web adapter: missing access_token")
	}
	teamID, err := runwayWebTeamID(session)
	if err != nil {
		return RunwayTask{}, err
	}

	// 单账号并发 ≤1：整个创建序列持同一把锁。
	a.mu.Lock()
	defer a.mu.Unlock()

	// 创建间隔 ≥30 秒：冷却期内拒绝新任务。
	if !a.lastCreate.IsZero() {
		if wait := time.Until(a.lastCreate.Add(a.createInterval)); wait > 0 {
			return RunwayTask{}, &RunwayHTTPError{Stage: "workspace_cooldown", Status: http.StatusTooManyRequests}
		}
	}

	// 0. 如传入首帧/尾帧/多图参考，先保序上传到 Runway 资产存储。
	var uploadedMedia RunwayUploadedMedia
	if hasImage {
		uploadedMedia, err = a.uploadTaskMedia(ctx, session, teamID, spec, req)
		if err != nil {
			return RunwayTask{}, err
		}
	}

	// 1. 建会话。
	sessionBody, err := a.do(ctx, session, teamID, "create_session", http.MethodPost, "/v1/sessions", map[string]any{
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
	assetBody, err := a.do(ctx, session, teamID, "create_asset_group", http.MethodPost, "/v1/sessions/"+url.PathEscape(sessionID)+"/assetGroup", nil)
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

	// 3. 组装精确模型载荷并建任务。
	// 仅在任务成功创建、结果不确定（5xx/网络中断）或触发 429 限流时计入 30s 冷却，
	// 避免单次明确的 400 参数/积分/鉴权拒绝把整个工作区误锁 30 秒。
	taskType, options, err := BuildRunwayTaskPayloadWithMedia(spec, req, assetGroupID, uploadedMedia)
	if err != nil {
		return RunwayTask{}, err
	}
	taskBody, err := a.do(ctx, session, teamID, "submit_task", http.MethodPost, "/v1/tasks", map[string]any{
		"taskType":  taskType,
		"options":   options,
		"asTeamId":  teamID,
		"sessionId": sessionID,
	})
	if err != nil {
		var httpErr *RunwayHTTPError
		if !errors.As(err, &httpErr) || httpErr.Ambiguous || httpErr.Status == http.StatusTooManyRequests {
			a.lastCreate = time.Now()
		}
		return RunwayTask{}, err
	}
	a.lastCreate = time.Now()
	// 真实响应为 {"task": {...}} 嵌套形态，同时兼容平铺形态。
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
	taskDuration := extractRunwayTaskDuration(taskBody, taskPrefix)
	if taskDuration <= 0 {
		taskDuration = req.DurationSeconds
	}
	return RunwayTask{
		ID:              taskID,
		Status:          status,
		Model:           spec.ID,
		DurationSeconds: taskDuration,
	}, nil
}

// uploadTaskMedia uploads first frame, end frame, and/or multi-image references to Runway.
// Bounded concurrency (max 3, matching Runway web app's p-limit(3)) preserves exact slot ordering
// so referenceImages[0..N-1] maps 1-to-1 to prompt mentions (@图片1/@Image 1 ... @图片N/@Image N).
func (a *WebRunwayAdapter) uploadTaskMedia(ctx context.Context, session RunwaySession, teamID string, spec RunwayModelSpec, req RunwayCreateRequest) (RunwayUploadedMedia, error) {
	type uploadJob struct {
		kind   string // "first", "end", "ref"
		idx    int
		prefix string
		input  RunwayImageInput
	}
	jobs := make([]uploadJob, 0, 2+len(req.ReferenceImages))
	if req.HasFirstFrame() {
		jobs = append(jobs, uploadJob{kind: "first", prefix: "input", input: req.FirstFrameInput()})
	}
	if req.HasEndFrame() {
		jobs = append(jobs, uploadJob{kind: "end", prefix: "end_frame", input: req.EndFrameInput()})
	}
	for i, ref := range req.ReferenceImages {
		jobs = append(jobs, uploadJob{kind: "ref", idx: i, prefix: fmt.Sprintf("ref_%d", i+1), input: ref})
	}
	var media RunwayUploadedMedia
	if len(jobs) == 0 {
		return media, nil
	}
	if len(req.ReferenceImages) > 0 {
		media.References = make([]*RunwayUploadedAsset, len(req.ReferenceImages))
	}
	if len(jobs) == 1 {
		asset, err := a.uploadSingleImage(ctx, session, teamID, jobs[0].input, jobs[0].prefix, spec.RequiresDatasetAssetID)
		if err != nil {
			return RunwayUploadedMedia{}, err
		}
		switch jobs[0].kind {
		case "first":
			media.FirstFrame = asset
		case "end":
			media.EndFrame = asset
		case "ref":
			media.References[jobs[0].idx] = asset
		}
		return media, nil
	}

	uploadCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	const maxConcurrentUploads = 3
	sem := make(chan struct{}, maxConcurrentUploads)
	var (
		wg       sync.WaitGroup
		resMu    sync.Mutex
		firstErr error
	)
	for _, j := range jobs {
		j := j
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-uploadCtx.Done():
				return
			}
			asset, err := a.uploadSingleImage(uploadCtx, session, teamID, j.input, j.prefix, spec.RequiresDatasetAssetID)
			resMu.Lock()
			defer resMu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				return
			}
			switch j.kind {
			case "first":
				media.FirstFrame = asset
			case "end":
				media.EndFrame = asset
			case "ref":
				media.References[j.idx] = asset
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return RunwayUploadedMedia{}, firstErr
	}
	return media, nil
}

// uploadSingleImage decodes a data URL or fetches a public HTTPS image URL and uploads it
// via Runway's verified 3-step /v1/uploads -> S3 PUT -> /v1/uploads/{id}/complete flow,
// optionally registering a genuine Runway dataset asset via POST /v1/datasets (matching app.runwayml.com).
func (a *WebRunwayAdapter) uploadSingleImage(ctx context.Context, session RunwaySession, teamID string, input RunwayImageInput, filenamePrefix string, registerDataset bool) (*RunwayUploadedAsset, error) {
	imgBytes, ext, err := a.resolveImageBytes(ctx, input)
	if err != nil {
		return nil, err
	}
	width, height := decodeRunwayImageDimensions(imgBytes)
	filename := filenamePrefix + "." + ext

	initBody, err := a.do(ctx, session, teamID, "create_upload", http.MethodPost,
		"/v1/uploads?asTeamId="+url.QueryEscape(teamID),
		map[string]any{
			"filename":      filename,
			"numberOfParts": 1,
			"type":          "DATASET",
		})
	if err != nil {
		return nil, err
	}
	uploadID := strings.TrimSpace(gjson.GetBytes(initBody, "id").String())
	putURL := strings.TrimSpace(gjson.GetBytes(initBody, "uploadUrls.0").String())
	if uploadID == "" || putURL == "" {
		return nil, fmt.Errorf("runway web adapter: upload init response missing id or uploadUrl")
	}
	putCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	putReq, err := http.NewRequestWithContext(putCtx, http.MethodPut, putURL, bytes.NewReader(imgBytes))
	if err != nil {
		return nil, fmt.Errorf("runway web adapter: build upload PUT: %w", err)
	}
	gjson.GetBytes(initBody, "uploadHeaders").ForEach(func(k, v gjson.Result) bool {
		if ks := strings.TrimSpace(k.String()); ks != "" {
			putReq.Header.Set(ks, v.String())
		}
		return true
	})
	var putResp *http.Response
	if session.Upstream != nil {
		putResp, err = session.Upstream.Do(putReq, session.ProxyURL, session.AccountID, 1)
	} else {
		putResp, err = a.client.Do(putReq)
	}
	if err != nil {
		return nil, &RunwayHTTPError{Stage: "upload_put"}
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(putResp.Body, 64<<10))
	putResp.Body.Close()
	if putResp.StatusCode < 200 || putResp.StatusCode >= 300 {
		return nil, &RunwayHTTPError{Stage: "upload_put", Status: putResp.StatusCode}
	}
	rawETag := strings.TrimSpace(putResp.Header.Get("ETag"))
	if rawETag == "" {
		return nil, fmt.Errorf("runway web adapter: upload PUT missing ETag")
	}
	var etag string
	if err := json.Unmarshal([]byte(rawETag), &etag); err != nil {
		etag = strings.Trim(rawETag, "\"")
	}
	compBody, err := a.do(ctx, session, teamID, "complete_upload", http.MethodPost,
		"/v1/uploads/"+url.PathEscape(uploadID)+"/complete?asTeamId="+url.QueryEscape(teamID),
		map[string]any{
			"parts": []map[string]any{{"PartNumber": 1, "ETag": etag}},
		})
	if err != nil {
		return nil, err
	}
	assetURL := strings.TrimSpace(gjson.GetBytes(compBody, "url").String())
	if assetURL == "" {
		return nil, fmt.Errorf("runway web adapter: complete upload response missing url")
	}
	assetID := strings.TrimSpace(gjson.GetBytes(compBody, "assetId").String())
	if assetID == "" {
		assetID = uploadID
	}

	// Runway web models with requiresImageAssetIds=true register the completed upload as a
	// dataset asset via POST /v1/datasets so referenceImages[].assetId points to a real asset record.
	if registerDataset {
		var teamIDVal any = teamID
		if numTeamID, convErr := strconv.ParseInt(teamID, 10, 64); convErr == nil {
			teamIDVal = numTeamID
		}
		meta := map[string]any{}
		if width > 0 && height > 0 {
			meta["size"] = map[string]any{"width": width, "height": height}
		}
		dsBody, dsErr := a.do(ctx, session, teamID, "create_dataset", http.MethodPost,
			"/v1/datasets?asTeamId="+url.QueryEscape(teamID),
			map[string]any{
				"fileCount":        1,
				"name":             filename,
				"uploadId":         uploadID,
				"previewUploadIds": []string{uploadID},
				"metadata":         meta,
				"type": map[string]any{
					"name":        "image",
					"type":        "image",
					"isDirectory": false,
				},
				"asTeamId": teamIDVal,
			})
		if dsErr != nil {
			var httpErr *RunwayHTTPError
			if errors.As(dsErr, &httpErr) && (httpErr.Status == http.StatusUnauthorized || httpErr.Status == http.StatusForbidden) {
				return nil, dsErr
			}
			logger.LegacyPrintf("service.runway", "create_dataset fallback to uploadId err=%v", dsErr)
		} else {
			if dsID := strings.TrimSpace(gjson.GetBytes(dsBody, "dataset.id").String()); dsID != "" {
				assetID = dsID
			} else if dsID := strings.TrimSpace(gjson.GetBytes(dsBody, "id").String()); dsID != "" {
				assetID = dsID
			}
			if dsURL := strings.TrimSpace(gjson.GetBytes(dsBody, "dataset.url").String()); dsURL != "" {
				assetURL = dsURL
			}
		}
	}

	return &RunwayUploadedAsset{
		AssetID: assetID,
		URL:     assetURL,
		Width:   width,
		Height:  height,
		Tag:     input.Tag,
	}, nil
}

func (a *WebRunwayAdapter) resolveImageBytes(ctx context.Context, input RunwayImageInput) ([]byte, string, error) {
	if dataURL := strings.TrimSpace(input.DataURL); dataURL != "" {
		comma := strings.IndexByte(dataURL, ',')
		if comma <= 0 {
			return nil, "", &RunwayHTTPError{Stage: "image_input", Status: http.StatusBadRequest}
		}
		meta := strings.ToLower(dataURL[:comma])
		if !strings.HasPrefix(meta, "data:image/") || !strings.Contains(meta, ";base64") {
			return nil, "", &RunwayHTTPError{Stage: "image_input", Status: http.StatusBadRequest}
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(dataURL[comma+1:]))
		if err != nil {
			return nil, "", &RunwayHTTPError{Stage: "image_input", Status: http.StatusBadRequest}
		}
		if len(raw) == 0 || len(raw) > runwayMaxUploadImageBytes {
			return nil, "", &RunwayHTTPError{Stage: "image_input", Status: http.StatusRequestEntityTooLarge}
		}
		ext, err := runwayImageExt(http.DetectContentType(raw))
		if err != nil {
			return nil, "", &RunwayHTTPError{Stage: "image_input", Status: http.StatusBadRequest}
		}
		return raw, ext, nil
	}

	rawURL := strings.TrimSpace(input.URL)
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return nil, "", &RunwayHTTPError{Stage: "image_input", Status: http.StatusBadRequest}
	}
	if parsed.Scheme != "https" && !(a.allowLocalImageFetch && parsed.Scheme == "http") {
		return nil, "", &RunwayHTTPError{Stage: "image_input", Status: http.StatusBadRequest}
	}
	fetchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	fetchReq, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", &RunwayHTTPError{Stage: "image_fetch", Status: http.StatusBadRequest}
	}
	client := a.safeImageFetchClient()
	resp, err := client.Do(fetchReq)
	if err != nil {
		return nil, "", &RunwayHTTPError{Stage: "image_fetch", Status: http.StatusBadGateway}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", &RunwayHTTPError{Stage: "image_fetch", Status: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, runwayMaxUploadImageBytes+1))
	if err != nil || len(data) == 0 || len(data) > runwayMaxUploadImageBytes {
		return nil, "", &RunwayHTTPError{Stage: "image_fetch", Status: http.StatusRequestEntityTooLarge}
	}
	ext, err := runwayImageExt(http.DetectContentType(data))
	if err != nil {
		return nil, "", &RunwayHTTPError{Stage: "image_input", Status: http.StatusBadRequest}
	}
	return data, ext, nil
}

// decodeRunwayImageDimensions extracts width/height from PNG, JPEG, or WebP bytes without full pixel decoding.
func decodeRunwayImageDimensions(data []byte) (int, int) {
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		return cfg.Width, cfg.Height
	}
	// Minimal WebP header parser (RIFF....WEBP -> VP8X / VP8L / VP8 ).
	if len(data) >= 30 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		chunk := string(data[12:16])
		switch chunk {
		case "VP8X":
			w := (int(data[24]) | (int(data[25]) << 8) | (int(data[26]) << 16)) + 1
			h := (int(data[27]) | (int(data[28]) << 8) | (int(data[29]) << 16)) + 1
			return w, h
		case "VP8L":
			if len(data) >= 25 && data[20] == 0x2f {
				bits := binary.LittleEndian.Uint32(data[21:25])
				w := int(bits&0x3fff) + 1
				h := int((bits>>14)&0x3fff) + 1
				return w, h
			}
		case "VP8 ":
			if len(data) >= 30 && data[23] == 0x9d && data[24] == 0x01 && data[25] == 0x2a {
				w := int(binary.LittleEndian.Uint16(data[26:28]) & 0x3fff)
				h := int(binary.LittleEndian.Uint16(data[28:30]) & 0x3fff)
				return w, h
			}
		}
	}
	return 0, 0
}

func runwayImageExt(mimeType string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0])) {
	case "image/png":
		return "png", nil
	case "image/jpeg":
		return "jpg", nil
	case "image/webp":
		return "webp", nil
	default:
		return "", fmt.Errorf("runway web adapter: unsupported image content type %q (png, jpeg, webp only)", mimeType)
	}
}

func (a *WebRunwayAdapter) safeImageFetchClient() *http.Client {
	if a.allowLocalImageFetch {
		return &http.Client{Timeout: 30 * time.Second}
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("runway web adapter: failed to resolve image host")
			}
			for _, ipAddr := range ips {
				if isPrivateOrReservedIP(ipAddr.IP) {
					return nil, fmt.Errorf("runway web adapter: private or reserved image host blocked")
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   30 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 || req.URL.Scheme != "https" {
				return fmt.Errorf("runway web adapter: invalid image redirect")
			}
			return nil
		},
	}
}

func isPrivateOrReservedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func extractRunwayTaskDuration(body []byte, prefix string) int {
	if d := int(gjson.GetBytes(body, prefix+"options.duration").Int()); d > 0 {
		return d
	}
	if s := int(gjson.GetBytes(body, prefix+"options.seconds").Int()); s > 0 {
		return s
	}
	if metaDur := gjson.GetBytes(body, prefix+"artifacts.0.metadata.durationSeconds").Float(); metaDur > 0 {
		return int(math.Round(metaDur))
	}
	return 0
}

// GetTask 查询任务状态；SUCCEEDED 时取 artifacts[0].url 为成品。
func (a *WebRunwayAdapter) GetTask(ctx context.Context, session RunwaySession, taskID string) (RunwayTask, error) {
	if !a.isWorkspace {
		return a.workspace(session).GetTask(ctx, session, taskID)
	}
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
	body, err := a.do(ctx, session, teamID, "get_task", http.MethodGet, "/v1/tasks/"+url.PathEscape(taskID)+"?asTeamId="+url.QueryEscape(teamID), nil)
	if err != nil {
		return RunwayTask{}, err
	}
	// 真实响应为 {"task": {...}} 嵌套形态，同时兼容平铺形态。
	taskPrefix := ""
	if gjson.GetBytes(body, "task").Exists() {
		taskPrefix = "task."
	}
	status, err := mapRunwayWebStatus(gjson.GetBytes(body, taskPrefix+"status").String())
	if err != nil {
		return RunwayTask{}, err
	}
	model := RunwayModelSeedance25
	if rawType := strings.TrimSpace(gjson.GetBytes(body, taskPrefix+"taskType").String()); rawType != "" {
		if spec, ok := LookupRunwayModelByTaskType(rawType); ok {
			model = spec.ID
		} else {
			model = rawType
		}
	}
	task := RunwayTask{
		ID:              taskID,
		Status:          status,
		Model:           model,
		DurationSeconds: extractRunwayTaskDuration(body, taskPrefix),
	}
	if status == "succeeded" {
		task.VideoURL = strings.TrimSpace(gjson.GetBytes(body, taskPrefix+"artifacts.0.url").String())
		task.ThumbnailURL = strings.TrimSpace(gjson.GetBytes(body, taskPrefix+"artifacts.0.previewUrls.0").String())
	}
	if status == "failed" {
		reasons := make([]string, 0, 4)
		seen := make(map[string]struct{}, 4)
		for _, field := range []string{"failureCode", "failure", "failureReason", "moderationReason", "error", "error.code", "error.message"} {
			res := gjson.GetBytes(body, taskPrefix+field)
			if res.Type != gjson.String {
				continue
			}
			v := strings.TrimSpace(res.String())
			if v == "" {
				continue
			}
			if _, dup := seen[v]; dup {
				continue
			}
			seen[v] = struct{}{}
			reasons = append(reasons, v)
		}
		task.FailureReason = strings.Join(reasons, " | ")
	}
	return task, nil
}

// DeleteTask：未确认删除端点，明确拒绝，绝不猜测端点。
func (a *WebRunwayAdapter) DeleteTask(ctx context.Context, session RunwaySession, taskID string) error {
	return fmt.Errorf("%w: delete endpoint is not confirmed by M0 packet capture", ErrRunwayWebUnsupported)
}

// GetCredits 返回 workspace 剩余 credits（permitted - used）。
func (a *WebRunwayAdapter) GetCredits(ctx context.Context, session RunwaySession) (int, error) {
	if !a.isWorkspace {
		return a.workspace(session).GetCredits(ctx, session)
	}
	if strings.TrimSpace(session.AccessToken) == "" {
		return -1, fmt.Errorf("runway web adapter: missing access_token")
	}
	teamID, err := runwayWebTeamID(session)
	if err != nil {
		return -1, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	body, err := a.do(ctx, session, teamID, "get_credits", http.MethodGet, "/v1/profile/features?asTeamId="+url.QueryEscape(teamID), nil)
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

// RunwayHTTPError never contains credentials, prompts or raw upstream response bodies.
type RunwayHTTPError struct {
	Stage               string
	Status              int
	Ambiguous           bool
	PolicyViolation     bool
	InsufficientCredits bool
	FailureCategory     string
	UpstreamCode        string
	UpstreamMessage     string
}

func (e *RunwayHTTPError) Error() string {
	return fmt.Sprintf("Runway upstream request failed (HTTP %d)", e.Status)
}

var (
	runwayErrorURLPattern    = regexp.MustCompile(`https?://\S+`)
	runwayErrorEmailPattern  = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	runwayErrorBearerPattern = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._\-+/=]{8,}`)
	runwayErrorAPIKeyPattern = regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{12,}`)
)

// extractRunwayUpstreamErrorSummary extracts a short, sanitized error code and message
// from a structured JSON error payload returned by api.runwayml.com so operators can
// diagnose HTTP 400 validation or credit rejections without ever logging secrets or prompts.
func extractRunwayUpstreamErrorSummary(status int, body []byte) (code string, message string, insufficientCredits bool) {
	if len(body) == 0 || !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return "", "", false
	}
	parts := make([]string, 0, 6)
	seen := make(map[string]struct{}, 6)
	addPart := func(raw string) {
		if len(parts) >= 6 {
			return
		}
		v := strings.TrimSpace(raw)
		if v == "" {
			return
		}
		if _, dup := seen[v]; dup {
			return
		}
		seen[v] = struct{}{}
		parts = append(parts, v)
	}

	for _, field := range []string{"code", "error.code", "error", "error.message", "message", "detail", "reason"} {
		res := gjson.GetBytes(body, field)
		switch {
		case res.Type == gjson.String:
			addPart(res.String())
		case res.IsArray():
			// NestJS / class-validator frequently returns {"message": ["err1", "err2"]}.
			res.ForEach(func(_, item gjson.Result) bool {
				if len(parts) >= 6 {
					return false
				}
				if item.Type == gjson.String {
					addPart(item.String())
				} else if msg := strings.TrimSpace(item.Get("message").String()); msg != "" {
					addPart(msg)
				}
				return true
			})
		}
	}
	// Zod / validation issue arrays (e.g. issues: [{path:["options","name"], message:"..."}])
	for _, arrField := range []string{"issues", "errors", "details", "formErrors", "error.issues", "error.errors", "error.details", "error.formErrors"} {
		arr := gjson.GetBytes(body, arrField)
		if !arr.IsArray() {
			continue
		}
		arr.ForEach(func(_, item gjson.Result) bool {
			if len(parts) >= 6 {
				return false
			}
			if item.Type == gjson.String {
				addPart(item.String())
				return true
			}
			var pathSegs []string
			if p := item.Get("path"); p.IsArray() {
				p.ForEach(func(_, seg gjson.Result) bool {
					if s := strings.TrimSpace(seg.String()); s != "" {
						pathSegs = append(pathSegs, s)
					}
					return true
				})
			} else if p.Type == gjson.String && strings.TrimSpace(p.String()) != "" {
				pathSegs = append(pathSegs, strings.TrimSpace(p.String()))
			}
			msg := strings.TrimSpace(item.Get("message").String())
			if len(pathSegs) > 0 && msg != "" {
				addPart(strings.Join(pathSegs, ".") + ": " + msg)
			} else if msg != "" {
				addPart(msg)
			}
			return true
		})
	}
	// Zod flattened fieldErrors maps (e.g. {"fieldErrors": {"options.name": ["Too long"]}})
	for _, mapField := range []string{"fieldErrors", "error.fieldErrors"} {
		m := gjson.GetBytes(body, mapField)
		if !m.IsObject() {
			continue
		}
		m.ForEach(func(k, v gjson.Result) bool {
			if len(parts) >= 6 {
				return false
			}
			fieldName := strings.TrimSpace(k.String())
			if fieldName == "" {
				return true
			}
			if v.IsArray() {
				v.ForEach(func(_, item gjson.Result) bool {
					if len(parts) >= 6 {
						return false
					}
					if item.Type == gjson.String && strings.TrimSpace(item.String()) != "" {
						addPart(fieldName + ": " + strings.TrimSpace(item.String()))
					}
					return true
				})
			} else if v.Type == gjson.String && strings.TrimSpace(v.String()) != "" {
				addPart(fieldName + ": " + strings.TrimSpace(v.String()))
			}
			return true
		})
	}

	combined := strings.Join(parts, " | ")
	combined = runwayJWTCandidatePattern.ReplaceAllString(combined, "[redacted]")
	combined = runwayErrorBearerPattern.ReplaceAllString(combined, "Bearer [redacted]")
	combined = runwayErrorAPIKeyPattern.ReplaceAllString(combined, "sk-[redacted]")
	combined = runwayErrorURLPattern.ReplaceAllString(combined, "[url]")
	combined = runwayErrorEmailPattern.ReplaceAllString(combined, "[email]")
	combined = strings.Join(strings.Fields(combined), " ")
	if runes := []rune(combined); len(runes) > 200 {
		combined = string(runes[:200]) + "..."
	}

	lower := strings.ToLower(combined)
	if (status == http.StatusBadRequest || status == http.StatusPaymentRequired || status == http.StatusForbidden) &&
		isRunwayInsufficientCreditsText(lower) {
		return "insufficient_credits", combined, true
	}
	if (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity) && combined != "" {
		return "validation_error", combined, false
	}
	return "", combined, false
}

func isRunwayInsufficientCreditsText(lower string) bool {
	if lower == "" {
		return false
	}
	for _, needle := range []string{
		"insufficient credit",
		"insufficient_credit",
		"insufficient plan credit",
		"insufficient_plan_credit",
		"not enough credit",
		"not enough plan credit",
		"out of credit",
		"out_of_credit",
		"credits exhausted",
		"credits_exhausted",
		"credit balance",
		"no credit",
		"exceeds remaining credit",
		"more credits required",
		"need more credit",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func (a *WebRunwayAdapter) workspace(session RunwaySession) *WebRunwayAdapter {
	id, _ := runwayWebTeamID(session)
	child := &WebRunwayAdapter{
		client:               a.client,
		baseURL:              a.baseURL,
		clientID:             a.clientID,
		vsSessionID:          a.vsSessionID,
		createInterval:       a.createInterval,
		allowLocalImageFetch: a.allowLocalImageFetch,
		isWorkspace:          true,
	}
	actual, _ := a.children.LoadOrStore(id, child)
	return actual.(*WebRunwayAdapter)
}

// RunwayMetadataExtraKey stores non-sensitive Runway workspace, plan and credits
// metadata inside Account.Extra so account lists and edit modals can display them.
const RunwayMetadataExtraKey = "runway_metadata"

var (
	runwayJWTCandidatePattern   = regexp.MustCompile(`[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)
	runwayBearerHeaderJWTPattern = regexp.MustCompile(`(?i)authorization["'\s:=]+bearer\s+([A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})`)
)

// RunwayWorkspaceInfo describes one Runway workspace/team returned after login or token inspection.
type RunwayWorkspaceInfo struct {
	ID               string `json:"id"`
	Username         string `json:"username,omitempty"`
	TeamName         string `json:"team_name,omitempty"`
	Email            string `json:"email,omitempty"`
	CurrentPlan      string `json:"current_plan,omitempty"`
	PlanExpiration   string `json:"plan_expiration,omitempty"`
	CreditsRemaining *int   `json:"credits_remaining,omitempty"`
	CreditsPermitted *int   `json:"credits_permitted,omitempty"`
	BoundAccountID   int64  `json:"bound_account_id,omitempty"`
	BoundAccountName string `json:"bound_account_name,omitempty"`
}

// RunwayLoginResult contains the website JWT session and workspace metadata
// obtained by signing in with Runway credentials or inspecting an SSO JWT.
// The password is never stored.
type RunwayLoginResult struct {
	AccessToken string                `json:"access_token"`
	ExpiresAt   *int64                `json:"expires_at,omitempty"`
	UserID      string                `json:"user_id,omitempty"`
	Email       string                `json:"email,omitempty"`
	Username    string                `json:"username,omitempty"`
	Teams       []RunwayWorkspaceInfo `json:"teams"`
	Warnings    []string              `json:"warnings,omitempty"`
}

// RunwayLoginError is returned when Runway web login or token inspection fails.
// It intentionally omits passwords, JWTs and raw upstream bodies.
type RunwayLoginError struct {
	Status  int
	Message string
}

func (e *RunwayLoginError) Error() string {
	if e == nil {
		return "Runway login failed"
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Status > 0 {
		return fmt.Sprintf("Runway login failed (HTTP %d)", e.Status)
	}
	return "Runway login failed"
}

// LoginRunwayWeb exchanges a Runway email/username and password for a website
// JWT access token and discovers available workspaces and credit balances.
func LoginRunwayWeb(ctx context.Context, upstream HTTPUpstream, proxyURL, identifier, password string) (*RunwayLoginResult, error) {
	if adapter, ok := RunwayAdapter().(*WebRunwayAdapter); ok && adapter != nil {
		return adapter.Login(ctx, upstream, proxyURL, identifier, password)
	}
	return NewWebRunwayAdapter().Login(ctx, upstream, proxyURL, identifier, password)
}

// InspectRunwayWebToken extracts a Runway JWT from raw input (plain JWT, Bearer header,
// Copy as cURL, or JSON blob) and queries available workspaces, plans and credit balances.
func InspectRunwayWebToken(ctx context.Context, upstream HTTPUpstream, proxyURL, rawInput string) (*RunwayLoginResult, error) {
	if adapter, ok := RunwayAdapter().(*WebRunwayAdapter); ok && adapter != nil {
		return adapter.InspectToken(ctx, upstream, proxyURL, rawInput)
	}
	return NewWebRunwayAdapter().InspectToken(ctx, upstream, proxyURL, rawInput)
}

// InspectRunwayWebTokenForWorkspace validates a pasted or stored Runway JWT and ensures
// preferredTeamID (when specified) is also probed for credits if absent from /v1/teams.
func InspectRunwayWebTokenForWorkspace(ctx context.Context, upstream HTTPUpstream, proxyURL, rawInput, preferredTeamID string) (*RunwayLoginResult, error) {
	if adapter, ok := RunwayAdapter().(*WebRunwayAdapter); ok && adapter != nil {
		return adapter.InspectTokenForWorkspace(ctx, upstream, proxyURL, rawInput, preferredTeamID)
	}
	return NewWebRunwayAdapter().InspectTokenForWorkspace(ctx, upstream, proxyURL, rawInput, preferredTeamID)
}

// ExtractRunwayToken extracts a valid JWT from plain JWT text, Authorization headers,
// Copy-as-cURL snippets, or JSON payloads. Returned errors never echo the input.
func ExtractRunwayToken(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", &RunwayLoginError{Status: http.StatusBadRequest, Message: "Please paste a Runway Access Token, Authorization header, or Copy as cURL snippet"}
	}
	if len(trimmed) > 256<<10 {
		return "", &RunwayLoginError{Status: http.StatusBadRequest, Message: "Input is too large; please paste a single token or cURL request"}
	}

	type scoredCandidate struct {
		token string
		bonus int
	}
	candidates := make([]scoredCandidate, 0, 4)
	indexByToken := make(map[string]int, 4)
	addCandidate := func(cand string, bonus int) {
		cand = strings.TrimSpace(cand)
		if cand == "" {
			return
		}
		if idx, ok := indexByToken[cand]; ok {
			if bonus > candidates[idx].bonus {
				candidates[idx].bonus = bonus
			}
			return
		}
		indexByToken[cand] = len(candidates)
		candidates = append(candidates, scoredCandidate{token: cand, bonus: bonus})
	}

	// Highest priority: explicit Authorization: Bearer <jwt> (e.g. Copy as cURL / HTTP headers).
	for _, sub := range runwayBearerHeaderJWTPattern.FindAllStringSubmatch(trimmed, 8) {
		if len(sub) >= 2 {
			addCandidate(sub[1], 8)
		}
	}

	// If input is valid JSON, check common token keys with priority bonus.
	if gjson.Valid(trimmed) {
		for _, path := range []string{"access_token", "token", "jwt", "authToken", "session.token", "session.access_token"} {
			if val := strings.TrimSpace(gjson.Get(trimmed, path).String()); val != "" {
				addCandidate(strings.TrimPrefix(strings.TrimPrefix(val, "Bearer "), "bearer "), 6)
			}
		}
	}

	// Scan for JWT-shaped tokens across raw text / headers / cURL commands.
	for _, match := range runwayJWTCandidatePattern.FindAllString(trimmed, 24) {
		addCandidate(match, 0)
	}

	nowUnix := time.Now().Unix()
	bestToken := ""
	bestScore := math.MinInt
	for _, cand := range candidates {
		score, ok := scoreRunwayJWTCandidate(cand.token, nowUnix)
		if !ok {
			continue
		}
		total := score + cand.bonus
		if total > bestScore {
			bestScore = total
			bestToken = cand.token
		}
	}
	if bestToken == "" {
		return "", &RunwayLoginError{Status: http.StatusBadRequest, Message: "No valid Runway JWT found; paste the Access Token, Bearer header, or Copy as cURL from app.runwayml.com"}
	}
	return bestToken, nil
}

func scoreRunwayJWTCandidate(token string, nowUnix int64) (int, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return 0, false
	}
	headerRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || !gjson.ValidBytes(headerRaw) || !gjson.ParseBytes(headerRaw).IsObject() {
		return 0, false
	}
	payloadRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !gjson.ValidBytes(payloadRaw) || !gjson.ParseBytes(payloadRaw).IsObject() {
		return 0, false
	}
	score := 1
	if gjson.GetBytes(payloadRaw, "id").Exists() {
		score += 4
	}
	if exp := gjson.GetBytes(payloadRaw, "exp").Int(); exp > 0 {
		score += 2
		if exp <= nowUnix {
			// Strongly prefer non-expired tokens when multiple JWTs appear in the same paste.
			score -= 12
		}
	}
	if gjson.GetBytes(payloadRaw, "email").Exists() {
		score += 2
	}
	if strings.Contains(strings.ToLower(string(payloadRaw)), "runway") {
		score += 2
	}
	return score, true
}

func (a *WebRunwayAdapter) doLoginRequest(ctx context.Context, upstream HTTPUpstream, proxyURL, method, path, bearerToken, teamID string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("runway web login: marshal request: %w", err)
		}
		reader = bytes.NewReader(payload)
	}
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, a.baseURL+path, reader)
	if err != nil {
		return 0, nil, fmt.Errorf("runway web login: build request: %w", err)
	}
	req.Header.Set("Origin", "https://app.runwayml.com")
	req.Header.Set("Referer", "https://app.runwayml.com/")
	req.Header.Set("x-runway-source-application", "web")
	req.Header.Set("x-runway-client-id", a.clientID)
	req.Header.Set("x-runway-vs-session-id", a.vsSessionID)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	if teamID != "" {
		req.Header.Set("x-runway-workspace", teamID)
	}

	var resp *http.Response
	if upstream != nil {
		resp, err = upstream.Do(req, strings.TrimSpace(proxyURL), 0, 1)
	} else {
		client := a.client
		if trimmedProxy := strings.TrimSpace(proxyURL); trimmedProxy != "" {
			if parsedProxy, parseErr := url.Parse(trimmedProxy); parseErr == nil {
				client = &http.Client{
					Timeout:   30 * time.Second,
					Transport: &http.Transport{Proxy: http.ProxyURL(parsedProxy)},
				}
			}
		}
		resp, err = client.Do(req)
	}
	if err != nil {
		return 0, nil, &RunwayLoginError{Message: "Failed to connect to Runway authentication server"}
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return resp.StatusCode, nil, &RunwayLoginError{Status: resp.StatusCode, Message: "Failed to read Runway authentication response"}
	}
	return resp.StatusCode, respBody, nil
}

// ParseRunwayJWTClaims parses non-cryptographic metadata claims (id, email, exp)
// from a Runway JWT payload. Non-JWT strings return empty values.
func ParseRunwayJWTClaims(token string) (userID, email string, expiresAt *int64) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return "", "", nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !gjson.ValidBytes(raw) {
		return "", "", nil
	}
	idVal := gjson.GetBytes(raw, "id")
	if idVal.Exists() {
		userID = strings.TrimSpace(idVal.String())
	}
	email = strings.TrimSpace(gjson.GetBytes(raw, "email").String())
	if exp := gjson.GetBytes(raw, "exp").Int(); exp > 0 {
		expCopy := exp
		expiresAt = &expCopy
	}
	return userID, email, expiresAt
}

func parseRunwayJWTClaims(token string) (userID, email string, expiresAt *int64) {
	return ParseRunwayJWTClaims(token)
}

func classifyRunwayLoginFailure(status int, body []byte) *RunwayLoginError {
	lower := strings.ToLower(string(body))
	switch {
	case strings.Contains(lower, "captcha") || strings.Contains(lower, "turnstile") || strings.Contains(lower, "cloudflare") || strings.Contains(lower, "challenge"):
		return &RunwayLoginError{Status: status, Message: "Runway blocked password login with a security challenge; please select a residential proxy or use Google/Apple/SSO import"}
	case strings.Contains(lower, "two-factor") || strings.Contains(lower, "two factor") || strings.Contains(lower, "2fa") || strings.Contains(lower, "mfa") || strings.Contains(lower, "totp"):
		return &RunwayLoginError{Status: status, Message: "This Runway account has 2FA enabled; please sign in on app.runwayml.com and use SSO/Token import"}
	case strings.Contains(lower, "sso") || strings.Contains(lower, "google") || strings.Contains(lower, "apple") || strings.Contains(lower, "oauth"):
		return &RunwayLoginError{Status: status, Message: "This Runway account requires Google/Apple SSO login; switch to the SSO tab to import your session"}
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &RunwayLoginError{Status: status, Message: "Invalid Runway email/username or password (or SSO-only account)"}
	case http.StatusTooManyRequests:
		return &RunwayLoginError{Status: status, Message: "Runway login rate limited; please try again later or switch proxy"}
	default:
		return &RunwayLoginError{Status: status, Message: fmt.Sprintf("Runway login failed (HTTP %d)", status)}
	}
}

// Login authenticates against api.runwayml.com/v1/login and loads workspaces & credit balances.
// Passwords and JWTs are never included in returned errors.
func (a *WebRunwayAdapter) Login(ctx context.Context, upstream HTTPUpstream, proxyURL, identifier, password string) (*RunwayLoginResult, error) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "" || strings.TrimSpace(password) == "" {
		return nil, &RunwayLoginError{Status: http.StatusBadRequest, Message: "Email/username and password are required"}
	}
	payload := map[string]any{
		"password":  password,
		"machineId": nil,
	}
	if strings.Contains(identifier, "@") {
		payload["email"] = identifier
	} else {
		payload["username"] = identifier
	}

	status, loginBody, err := a.doLoginRequest(ctx, upstream, proxyURL, http.MethodPost, "/v1/login", "", "", payload)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, classifyRunwayLoginFailure(status, loginBody)
	}

	token := strings.TrimSpace(gjson.GetBytes(loginBody, "token").String())
	if token == "" {
		return nil, &RunwayLoginError{Status: http.StatusBadGateway, Message: "Runway login response did not include an access token"}
	}

	fallbackEmail := ""
	if strings.Contains(identifier, "@") {
		fallbackEmail = identifier
	}
	return a.inspectExtractedToken(ctx, upstream, proxyURL, token, fallbackEmail, false, "")
}

// InspectToken validates a pasted Runway JWT (or Bearer/cURL/JSON containing one)
// and queries workspaces, plans, and credits.
func (a *WebRunwayAdapter) InspectToken(ctx context.Context, upstream HTTPUpstream, proxyURL, rawInput string) (*RunwayLoginResult, error) {
	return a.InspectTokenForWorkspace(ctx, upstream, proxyURL, rawInput, "")
}

// InspectTokenForWorkspace validates a Runway JWT and ensures preferredTeamID
// (if non-empty and not in /v1/teams) is still checked for credits.
func (a *WebRunwayAdapter) InspectTokenForWorkspace(ctx context.Context, upstream HTTPUpstream, proxyURL, rawInput, preferredTeamID string) (*RunwayLoginResult, error) {
	token, err := ExtractRunwayToken(rawInput)
	if err != nil {
		return nil, err
	}
	return a.inspectExtractedToken(ctx, upstream, proxyURL, token, "", true, strings.TrimSpace(preferredTeamID))
}

func (a *WebRunwayAdapter) inspectExtractedToken(ctx context.Context, upstream HTTPUpstream, proxyURL, token, fallbackEmail string, strictAuth bool, preferredTeamID string) (*RunwayLoginResult, error) {
	userID, jwtEmail, expiresAt := ParseRunwayJWTClaims(token)
	if expiresAt != nil && *expiresAt <= time.Now().Unix() {
		return nil, &RunwayLoginError{Status: http.StatusUnauthorized, Message: "Runway Access Token has expired; please sign in again to get a fresh token"}
	}

	result := &RunwayLoginResult{
		AccessToken: token,
		ExpiresAt:   expiresAt,
		UserID:      userID,
		Email:       jwtEmail,
		Teams:       make([]RunwayWorkspaceInfo, 0, 2),
	}
	if result.Email == "" && fallbackEmail != "" {
		result.Email = fallbackEmail
	}

	// Discover workspaces via GET /v1/teams
	teamsOK := false
	teamsStatus, teamsBody, teamsErr := a.doLoginRequest(ctx, upstream, proxyURL, http.MethodGet, "/v1/teams", token, userID, nil)
	if teamsErr == nil && teamsStatus >= 200 && teamsStatus < 300 {
		teamsOK = true
		gjson.GetBytes(teamsBody, "teams").ForEach(func(_, item gjson.Result) bool {
			id := strings.TrimSpace(item.Get("id").String())
			if id == "" {
				return true
			}
			ws := RunwayWorkspaceInfo{
				ID:             id,
				Username:       strings.TrimSpace(item.Get("username").String()),
				TeamName:       strings.TrimSpace(item.Get("teamName").String()),
				Email:          strings.TrimSpace(item.Get("email").String()),
				CurrentPlan:    strings.TrimSpace(item.Get("currentPlan").String()),
				PlanExpiration: strings.TrimSpace(item.Get("planExpiration").String()),
			}
			if result.Username == "" && ws.Username != "" {
				result.Username = ws.Username
			}
			if result.Email == "" && ws.Email != "" {
				result.Email = ws.Email
			}
			result.Teams = append(result.Teams, ws)
			return true
		})
	} else {
		if strictAuth && (teamsStatus == http.StatusUnauthorized || teamsStatus == http.StatusForbidden) {
			return nil, &RunwayLoginError{Status: http.StatusUnauthorized, Message: "Runway Access Token is invalid or expired"}
		}
		if teamsErr != nil {
			result.Warnings = append(result.Warnings, "Failed to load Runway workspaces (network/proxy error); fell back to token Workspace ID")
		} else {
			result.Warnings = append(result.Warnings, fmt.Sprintf("Failed to load Runway workspaces (HTTP %d); fell back to token Workspace ID", teamsStatus))
		}
	}

	if len(result.Teams) == 0 && userID != "" {
		result.Teams = append(result.Teams, RunwayWorkspaceInfo{
			ID:    userID,
			Email: result.Email,
		})
	}
	// When refreshing a specific bound workspace, ensure it is present for credit probing
	// even if /v1/teams failed or omitted it, so we never attribute another workspace's credits.
	if preferredTeamID != "" {
		foundPreferred := false
		for i := range result.Teams {
			if result.Teams[i].ID == preferredTeamID {
				foundPreferred = true
				break
			}
		}
		if !foundPreferred {
			result.Teams = append([]RunwayWorkspaceInfo{{ID: preferredTeamID}}, result.Teams...)
			if teamsOK {
				result.Warnings = append(result.Warnings, fmt.Sprintf("Bound workspace %s was not listed in Runway /v1/teams; probed credits directly", preferredTeamID))
			}
		}
	}

	// Query credit balances for up to 15 discovered workspaces
	maxTeamsToProbe := len(result.Teams)
	if maxTeamsToProbe > 15 {
		result.Warnings = append(result.Warnings, fmt.Sprintf("Account has %d workspaces; credits were loaded for the first 15", maxTeamsToProbe))
		maxTeamsToProbe = 15
	}
	creditsFailedCount := 0
	anyFeatureAuthFailed := false
	for i := 0; i < maxTeamsToProbe; i++ {
		teamID := result.Teams[i].ID
		if teamID == "" {
			continue
		}
		featStatus, featBody, featErr := a.doLoginRequest(
			ctx,
			upstream,
			proxyURL,
			http.MethodGet,
			"/v1/profile/features?asTeamId="+url.QueryEscape(teamID),
			token,
			teamID,
			nil,
		)
		if featErr != nil || featStatus < 200 || featStatus >= 300 {
			creditsFailedCount++
			if featStatus == http.StatusUnauthorized || featStatus == http.StatusForbidden {
				anyFeatureAuthFailed = true
			}
			continue
		}
		permitted := gjson.GetBytes(featBody, "features.permitted.numPlanCredits")
		used := gjson.GetBytes(featBody, "features.used.numPlanCredits")
		if permitted.Exists() && used.Exists() {
			permVal := int(permitted.Int())
			remVal := int(permitted.Int() - used.Int())
			result.Teams[i].CreditsPermitted = &permVal
			result.Teams[i].CreditsRemaining = &remVal
		}
	}
	if strictAuth && !teamsOK && (anyFeatureAuthFailed || (maxTeamsToProbe > 0 && creditsFailedCount == maxTeamsToProbe)) {
		if anyFeatureAuthFailed {
			return nil, &RunwayLoginError{Status: http.StatusUnauthorized, Message: "Runway Access Token is invalid or expired"}
		}
		return nil, &RunwayLoginError{Status: http.StatusBadGateway, Message: "Failed to verify Runway Access Token against api.runwayml.com; check network or proxy settings"}
	}
	if creditsFailedCount > 0 {
		result.Warnings = append(result.Warnings, fmt.Sprintf("Could not fetch credits for %d workspace(s); you can retry refresh later", creditsFailedCount))
	}

	return result, nil
}
