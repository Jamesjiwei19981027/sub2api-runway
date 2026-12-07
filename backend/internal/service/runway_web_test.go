package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// mockRunwayWeb 是 httptest 模拟的 api.runwayml.com：只认 "test-token"
// 占位凭据，不触网、不花 credits。
type mockRunwayWeb struct {
	server   *httptest.Server
	requests int64
	// statusSeq 控制轮询每次返回的上游状态。
	statusSeq []string
	statusIdx int64
	// lastClientID / lastVsSessionID 记录最近一次请求的两 UUID，用于断言复用。
	lastClientID    string
	lastVsSessionID string
	// sawSourceAppVersion 为 true 表示收到不应带的头。
	sawSourceAppVersion bool
	// createTaskBody 记录最近一次 POST /v1/tasks 的请求体。
	createTaskBody map[string]any
	// uploadCount 记录 S3 PUT 上传次数。
	uploadCount int64
}

func newMockRunwayWeb(t *testing.T) *mockRunwayWeb {
	t.Helper()
	m := &mockRunwayWeb{statusSeq: []string{"PENDING"}}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&m.requests, 1)
		if r.Method == http.MethodPut && r.URL.Path == "/upload-put" {
			atomic.AddInt64(&m.uploadCount, 1)
			w.Header().Set("ETag", `"etag-test-1"`)
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("x-runway-workspace") != "team-test" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Header.Get("x-runway-source-application") != "web" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Header.Get("x-runway-source-application-version") != "" {
			m.sawSourceAppVersion = true
		}
		m.lastClientID = r.Header.Get("x-runway-client-id")
		m.lastVsSessionID = r.Header.Get("x-runway-vs-session-id")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/uploads":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":            "upload-1",
				"uploadUrls":    []string{m.server.URL + "/upload-put"},
				"uploadHeaders": map[string]any{"Content-Type": "image/png"},
			})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/uploads/") && strings.HasSuffix(r.URL.Path, "/complete"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url":     "https://dnznrvs05pmza.cloudfront.net/test-upload-1.png",
				"assetId": "asset-upload-1",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions":
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "sess-1"}})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/sessions/") && strings.HasSuffix(r.URL.Path, "/assetGroup"):
			_ = json.NewEncoder(w).Encode(map[string]any{"assetGroup": map[string]any{"id": "ag-1"}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/tasks":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			m.createTaskBody = body
			_ = json.NewEncoder(w).Encode(map[string]any{
				"task": map[string]any{
					"id":     "task-1",
					"status": "PENDING",
					"options": map[string]any{
						"duration": 5, "resolution": "720p",
					},
				},
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/tasks/"):
			idx := int(atomic.AddInt64(&m.statusIdx, 1)) - 1
			status := m.statusSeq[idx%len(m.statusSeq)]
			task := map[string]any{
				"id":     "task-1",
				"status": status,
				"options": map[string]any{
					"duration": 5,
				},
			}
			if m.createTaskBody != nil {
				task["taskType"] = m.createTaskBody["taskType"]
				task["options"] = m.createTaskBody["options"]
			}
			if status == "SUCCEEDED" {
				task["artifacts"] = []any{map[string]any{"url": "https://example.com/out.mp4"}}
			}
			if status == "FAILED" {
				task["error"] = "render failed"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"task": task})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/profile/features":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"features": map[string]any{
					"permitted": map[string]any{"numPlanCredits": 9500},
					"used":      map[string]any{"numPlanCredits": 2894},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	m.server = httptest.NewServer(mux)
	t.Cleanup(m.server.Close)
	return m
}

func newTestWebRunwayAdapter(m *mockRunwayWeb) *WebRunwayAdapter {
	a := NewWebRunwayAdapter()
	a.baseURL = m.server.URL
	a.createInterval = 0 // 测试跳过 30 秒创建间隔等待
	return a
}

func testRunwaySession() RunwaySession {
	return RunwaySession{AccessToken: "test-token", TeamID: "team-test"}
}

func TestWebRunwayAdapterKling4(t *testing.T) {
	m := newMockRunwayWeb(t)
	a := newTestWebRunwayAdapter(m)
	req, err := ParseRunwayRequest([]byte(`{"model":"kling_4","prompt":"Test clip"}`))
	require.NoError(t, err)
	task, err := a.CreateTask(context.Background(), testRunwaySession(), req)
	require.NoError(t, err)
	require.Equal(t, RunwayModelKling4, task.Model)
	require.Equal(t, "kling_4", m.createTaskBody["taskType"])
	require.Equal(t, map[string]any{
		"name": "Kling 4_0 - Test clip", "textPrompt": "Test clip",
		"duration": float64(3), "aspectRatio": "16:9", "resolution": "720p",
		"exploreMode": false, "creationSource": "tool-mode", "assetGroupId": "ag-1",
	}, m.createTaskBody["options"])

	m.statusSeq = []string{"SUCCEEDED"}
	completed, err := a.GetTask(context.Background(), testRunwaySession(), task.ID)
	require.NoError(t, err)
	require.Equal(t, RunwayModelKling4, completed.Model)
	require.Equal(t, "succeeded", completed.Status)
	require.Equal(t, 3, completed.DurationSeconds)
	require.Equal(t, "https://example.com/out.mp4", completed.VideoURL)

	req5, err := ParseRunwayRequest([]byte(`{"model":"kling_4","prompt":"Test clip","duration":5,"resolution":"1080p","ratio":"9:16","generate_audio":true}`))
	require.NoError(t, err)
	require.Equal(t, 5, req5.DurationSeconds)
	require.Equal(t, "1080p", req5.Resolution)
	require.Equal(t, "9:16", req5.Ratio)

	_, err = ParseRunwayRequest([]byte(`{"model":"kling_4","prompt":"Test clip","duration":2}`))
	require.Error(t, err)
	_, err = ParseRunwayRequest([]byte(`{"model":"kling_4","prompt":"Test clip","duration":31}`))
	require.Error(t, err)
}

func TestWebRunwayAdapterCreateTask(t *testing.T) {
	m := newMockRunwayWeb(t)
	a := newTestWebRunwayAdapter(m)
	task, err := a.CreateTask(context.Background(), testRunwaySession(), RunwayCreateRequest{
		Model:           "seedance-2-5",
		Prompt:          "海浪轻轻拍打沙滩",
		DurationSeconds: 5,
		Ratio:           "16:9",
		Resolution:      "720p",
	})
	require.NoError(t, err)
	require.Equal(t, "task-1", task.ID)
	require.Equal(t, "queued", task.Status) // PENDING→queued，只建任务不轮询
	require.Equal(t, "seedance-2-5", task.Model)
	require.Equal(t, 5, task.DurationSeconds)

	// 请求体按 M0 结构。
	require.NotNil(t, m.createTaskBody)
	require.Equal(t, "seedance_2_5", m.createTaskBody["taskType"])
	opts, ok := m.createTaskBody["options"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "Seedance 2_5 - 海浪轻轻拍打沙滩", opts["name"])
	require.Equal(t, "海浪轻轻拍打沙滩", opts["textPrompt"])
	require.Equal(t, float64(5), opts["duration"])
	require.Equal(t, "16:9", opts["aspectRatio"])
	require.Equal(t, "720p", opts["resolution"])
	require.Equal(t, true, opts["generateAudio"])
	require.Equal(t, "mov", opts["output_format"])
	require.Equal(t, "tool-mode", opts["creationSource"])
	require.Equal(t, "ag-1", opts["assetGroupId"])
	require.Equal(t, "team-test", m.createTaskBody["asTeamId"])
	require.Equal(t, "sess-1", m.createTaskBody["sessionId"])

	// 两 UUID 已带且实例内复用；不带 source-application-version。
	require.NotEmpty(t, m.lastClientID)
	require.NotEmpty(t, m.lastVsSessionID)
	require.False(t, m.sawSourceAppVersion)
	firstClient, firstVs := m.lastClientID, m.lastVsSessionID
	_, err = a.GetCredits(context.Background(), testRunwaySession())
	require.NoError(t, err)
	require.Equal(t, firstClient, m.lastClientID)
	require.Equal(t, firstVs, m.lastVsSessionID)
}

func TestRunwaySubmissionDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		stage, status, reason string
		httpStatus            int
	}{
		{"workspace_cooldown", "failed", "upstream_rejected", http.StatusTooManyRequests},
		{"create_session", "failed", "upstream_rejected", http.StatusUnauthorized},
		{"create_asset_group", "failed", "upstream_rejected", http.StatusForbidden},
		{"submit_task", "submission_unknown", "upstream_submission_uncertain", http.StatusBadGateway},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/v1/sessions" && tc.stage != "create_session":
					_, _ = w.Write([]byte(`{"id":"test-session"}`))
				case strings.HasSuffix(r.URL.Path, "/assetGroup") && tc.stage != "create_asset_group":
					_, _ = w.Write([]byte(`{"id":"test-asset-group"}`))
				default:
					w.WriteHeader(tc.httpStatus)
					_, _ = w.Write([]byte("private upstream response"))
				}
			}))
			defer server.Close()
			adapter := NewWebRunwayAdapter()
			adapter.baseURL = server.URL
			adapter.isWorkspace = true
			if tc.stage == "workspace_cooldown" {
				adapter.lastCreate = time.Now()
			}

			_, err := adapter.CreateTask(context.Background(), testRunwaySession(), RunwayCreateRequest{
				Model: RunwayModelSeedance25, Prompt: "Test clip",
			})
			require.Error(t, err)
			job := &RunwayVideoJob{}
			job.recordSubmissionError(err)
			require.Equal(t, tc.status, job.Status)
			require.Equal(t, tc.reason, job.Failure)
			require.Equal(t, &runwaySubmissionError{Stage: tc.stage, HTTPStatus: tc.httpStatus}, job.Public()["submission_error"])
			public, err := json.Marshal(job.Public())
			require.NoError(t, err)
			require.NotContains(t, string(public), "private upstream response")
		})
	}
}

func TestWebRunwayAdapterGetTaskStatusMapping(t *testing.T) {
	m := newMockRunwayWeb(t)
	m.statusSeq = []string{"PENDING", "RUNNING", "SUCCEEDED", "FAILED", "CANCELED"}
	a := newTestWebRunwayAdapter(m)
	want := []struct {
		status   string
		videoURL string
		reason   string
	}{
		{"queued", "", ""},
		{"running", "", ""},
		{"succeeded", "https://example.com/out.mp4", ""},
		{"failed", "", "render failed"},
		{"cancelled", "", ""},
	}
	for _, w := range want {
		task, err := a.GetTask(context.Background(), testRunwaySession(), "task-1")
		require.NoError(t, err)
		require.Equal(t, w.status, task.Status)
		require.Equal(t, w.videoURL, task.VideoURL)
		require.Equal(t, w.reason, task.FailureReason)
	}
}

func TestWebRunwayAdapterGetTaskUnknownStatusFailsClosed(t *testing.T) {
	m := newMockRunwayWeb(t)
	m.statusSeq = []string{"WEIRD"}
	a := newTestWebRunwayAdapter(m)
	_, err := a.GetTask(context.Background(), testRunwaySession(), "task-1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown task status")
}

func TestWebRunwayAdapterGetCredits(t *testing.T) {
	m := newMockRunwayWeb(t)
	a := newTestWebRunwayAdapter(m)
	credits, err := a.GetCredits(context.Background(), testRunwaySession())
	require.NoError(t, err)
	require.Equal(t, 6606, credits) // 9500 - 2894，与 M0 实测一致
}

func TestWebRunwayAdapter401NoRetry(t *testing.T) {
	m := newMockRunwayWeb(t)
	a := newTestWebRunwayAdapter(m)
	bad := RunwaySession{AccessToken: "wrong-token", TeamID: "team-test"}
	_, err := a.GetCredits(context.Background(), bad)
	require.Error(t, err)
	require.Contains(t, err.Error(), "401")
	require.EqualValues(t, 1, atomic.LoadInt64(&m.requests), "401 必须 0 次重试")
}

func TestWebRunwayAdapterRejectsUnknownModels(t *testing.T) {
	m := newMockRunwayWeb(t)
	a := newTestWebRunwayAdapter(m)
	_, err := a.CreateTask(context.Background(), testRunwaySession(), RunwayCreateRequest{
		Model: "unknown-runway-model", Prompt: "x", DurationSeconds: 5,
	})
	require.Error(t, err)
	require.ErrorIs(t, err, ErrRunwayWebUnsupported)
	require.EqualValues(t, 0, atomic.LoadInt64(&m.requests), "拒绝未知模型不得发出任何上游请求")
}

func TestWebRunwayAdapterImageToVideoUploadAndGuards(t *testing.T) {
	// 1x1 transparent PNG data URL
	const tinyPNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="

	m := newMockRunwayWeb(t)
	a := newTestWebRunwayAdapter(m)

	// 1) Pure I2V model without image must fail before any upstream call.
	_, err := a.CreateTask(context.Background(), testRunwaySession(), RunwayCreateRequest{
		Model: RunwayModelGen4Turbo, Prompt: "waves", DurationSeconds: 5,
	})
	require.Error(t, err)
	require.ErrorIs(t, err, ErrRunwayWebUnsupported)
	require.EqualValues(t, 0, atomic.LoadInt64(&m.requests))

	// 2) Loopback / private IP image URL must be blocked by SSRF guard before upstream call.
	_, err = a.CreateTask(context.Background(), testRunwaySession(), RunwayCreateRequest{
		Model: RunwayModelGen4Turbo, Prompt: "waves", DurationSeconds: 5,
		ImageURL: "http://127.0.0.1:8080/internal.png",
	})
	require.Error(t, err)
	require.EqualValues(t, 0, atomic.LoadInt64(&m.requests))

	// 3) Valid data URL uploads through /v1/uploads -> PUT -> /complete and creates gen4_turbo task.
	task, err := a.CreateTask(context.Background(), testRunwaySession(), RunwayCreateRequest{
		Model: RunwayModelGen4Turbo, Prompt: "waves", DurationSeconds: 5,
		ImageDataURL: tinyPNG,
	})
	require.NoError(t, err)
	require.Equal(t, RunwayModelGen4Turbo, task.Model)
	require.Equal(t, "gen4_turbo", m.createTaskBody["taskType"])
	require.EqualValues(t, 1, atomic.LoadInt64(&m.uploadCount))
	opts := m.createTaskBody["options"].(map[string]any)
	require.Equal(t, "https://dnznrvs05pmza.cloudfront.net/test-upload-1.png", opts["init_image"])
	require.Equal(t, "i2v", opts["route"])

	// 4) kling_2_6_pro switches taskType to kling_2_6_image_to_video when an image is provided.
	task2, err := a.CreateTask(context.Background(), testRunwaySession(), RunwayCreateRequest{
		Model: RunwayModelKling26Pro, Prompt: "camera pan", DurationSeconds: 5,
		ImageDataURL: tinyPNG,
	})
	require.NoError(t, err)
	require.Equal(t, RunwayModelKling26Pro, task2.Model)
	require.Equal(t, "kling_2_6_image_to_video", m.createTaskBody["taskType"])
}

func TestWebRunwayAdapterAllCatalogModelsCreateAndPoll(t *testing.T) {
	const tinyPNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="
	specs := AllRunwayModelSpecs()
	require.Equal(t, 41, len(specs), "catalog should cover all 41 Runway web video models")

	for _, spec := range specs {
		t.Run(spec.ID, func(t *testing.T) {
			m := newMockRunwayWeb(t)
			m.statusSeq = []string{"SUCCEEDED"}
			a := newTestWebRunwayAdapter(m)

			req := RunwayCreateRequest{
				Model:           spec.ID,
				Prompt:          "A calm ocean sunrise",
				DurationSeconds: spec.DefaultDuration,
				Resolution:      spec.DefaultResolution,
				Ratio:           spec.DefaultRatio,
			}
			if !spec.SupportsTextToVideo {
				req.ImageDataURL = tinyPNG
			}

			created, err := a.CreateTask(context.Background(), testRunwaySession(), req)
			require.NoError(t, err)
			require.Equal(t, spec.ID, created.Model)
			require.NotEmpty(t, m.createTaskBody["taskType"])
			require.NotEmpty(t, m.createTaskBody["options"])

			polled, err := a.GetTask(context.Background(), testRunwaySession(), created.ID)
			require.NoError(t, err)
			require.Equal(t, spec.ID, polled.Model)
			require.Equal(t, "succeeded", polled.Status)
			require.Equal(t, spec.DefaultDuration, polled.DurationSeconds)
			require.Equal(t, "https://example.com/out.mp4", polled.VideoURL)

			// Verify pricing family & credits lookup exist for every resolution.
			require.NotEmpty(t, CanonicalRunwayVideoPriceFamily(spec.ID))
			for _, res := range spec.Resolutions {
				credits := RunwayCreditsForResolution(spec.ID, spec.DefaultDuration, res)
				require.Greater(t, credits, 0, "model=%s res=%s", spec.ID, res)
			}
		})
	}
}

func TestWebRunwayAdapterDeleteUnsupported(t *testing.T) {
	m := newMockRunwayWeb(t)
	a := newTestWebRunwayAdapter(m)
	err := a.DeleteTask(context.Background(), testRunwaySession(), "task-1")
	require.Error(t, err)
	require.ErrorIs(t, err, ErrRunwayWebUnsupported)
	require.EqualValues(t, 0, atomic.LoadInt64(&m.requests), "删除不得猜测端点、不得发请求")
}

func TestWebRunwayAdapterMissingCredentials(t *testing.T) {
	m := newMockRunwayWeb(t)
	a := newTestWebRunwayAdapter(m)
	_, err := a.CreateTask(context.Background(), RunwaySession{}, RunwayCreateRequest{
		Model: "seedance-2-5", Prompt: "x", DurationSeconds: 5,
	})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "test-token")
	require.EqualValues(t, 0, atomic.LoadInt64(&m.requests))
}

// RunwayTaskKey 幂等：已带 "runway:" 前缀的不再叠加。
func TestRunwayTaskKeyIdempotent(t *testing.T) {
	require.Equal(t, "runway:abc123", RunwayTaskKey("abc123"))
	require.Equal(t, "runway:abc123", RunwayTaskKey("runway:abc123"))
	require.Equal(t, "runway:abc123", RunwayTaskKey("  runway:abc123 "))
	require.Equal(t, "runway:", RunwayTaskKey("")) // 空输入保持旧行为，不另改口径
}

// 去重键统一：handler 与 service 均以 "runway:<id>" 为稳定用量去重键，
// 不再产出 "grok-video:runway:<id>"。
func TestStableRunwayBillingRequestIDUnification(t *testing.T) {
	require.Equal(t, "runway:task-1", StableRunwayBillingRequestID("task-1"))
	require.Equal(t, "runway:task-1", StableRunwayBillingRequestID("runway:task-1"))
	require.Equal(t, "runway:task-1", RunwayTaskKey("task-1"))
	require.Equal(t, StableRunwayBillingRequestID("task-1"), RunwayTaskKey("task-1"))
	require.Equal(t, "", StableRunwayBillingRequestID(""))
	require.NotEqual(t, "grok-video:runway:task-1", StableRunwayBillingRequestID("task-1"))
}

func TestRunwayCreditsForResolution(t *testing.T) {
	require.Equal(t, 150, RunwayCreditsForResolution("seedance-2-5", 5, "720p"))
	require.Equal(t, 150, RunwayCreditsForResolution("seedance-2-5", 5, ""))
	require.Equal(t, 300, RunwayCreditsForResolution("seedance-2-5", 10, "720p"))
	require.Equal(t, 680, RunwayCreditsForResolution("seedance-2-5", 10, "1080p"))
	require.Equal(t, 150, RunwayCreditsFor("seedance-2-5", 5)) // 保持签名、按 720p 计
	require.Equal(t, -1, RunwayCreditsFor("seedance-2-5", 1))  // 1 秒拒绝，与 Parse 一致
	require.Equal(t, -1, RunwayCreditsFor("gen4.5", 1))
	require.Equal(t, 100, RunwayCreditsForResolution("seedance-2-5", 5, "480p"))
	require.Equal(t, 3300, RunwayCreditsForResolution("seedance-2-5", 30, "4k"))
	require.Equal(t, -1, RunwayCreditsForResolution("seedance-2-5", 30, "2160i"))
	require.Equal(t, 60, RunwayCreditsForResolution("gen4.5", 5, "720p"))
	require.Equal(t, 4, RunwayCreditsForResolution(RunwayModelXAIVideo15Lite, 2, "480p"))
	require.Equal(t, 6, RunwayCreditsForResolution(RunwayModelGeminiOmni12Flash, 3, "360p"))
	require.Equal(t, 240, RunwayCreditsForResolution(RunwayModelVeo31, 6, "720p"))
	require.Equal(t, 75, RunwayCreditsForResolution(RunwayModelHappyHorse10, 5, "720p"))
}

func TestWebRunwayAdapterSeedance25OutputSettings(t *testing.T) {
	m := newMockRunwayWeb(t)
	a := newTestWebRunwayAdapter(m)
	req, err := ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"Ocean","duration":30,"resolution":"4K","ratio":"9:16","generate_audio":false,"output_format":"MP4"}`))
	require.NoError(t, err)
	_, err = a.CreateTask(context.Background(), testRunwaySession(), req)
	require.NoError(t, err)
	require.Equal(t, "seedance_2_5", m.createTaskBody["taskType"])
	options := m.createTaskBody["options"].(map[string]any)
	require.Equal(t, float64(30), options["duration"])
	require.Equal(t, "4k", options["resolution"])
	require.Equal(t, "9:16", options["aspectRatio"])
	require.Equal(t, false, options["generateAudio"])
	require.Equal(t, "mp4", options["output_format"])
}
