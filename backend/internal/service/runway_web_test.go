package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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
	// uploadCount 记录 S3 PUT 上传次数；datasetCount 记录 POST /v1/datasets 次数。
	uploadCount   int64
	datasetCount  int64
	datasetStatus int // 非 0 时强制 /v1/datasets 返回该状态码（用于测试降级/401）
	uploadSeq     int64
	uploadMu      sync.Mutex
	uploadNames   map[string]string // uploadID -> filename
	datasetBodies []map[string]any
}

func newMockRunwayWeb(t *testing.T) *mockRunwayWeb {
	t.Helper()
	m := &mockRunwayWeb{
		statusSeq:   []string{"PENDING"},
		uploadNames: map[string]string{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&m.requests, 1)
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/upload-put") {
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
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			seq := atomic.AddInt64(&m.uploadSeq, 1)
			uploadID := fmt.Sprintf("upload-%d", seq)
			fname, _ := body["filename"].(string)
			m.uploadMu.Lock()
			m.uploadNames[uploadID] = fname
			m.uploadMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":            uploadID,
				"uploadUrls":    []string{m.server.URL + "/upload-put/" + uploadID},
				"uploadHeaders": map[string]any{"Content-Type": "image/png"},
			})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/uploads/") && strings.HasSuffix(r.URL.Path, "/complete"):
			uploadID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/uploads/"), "/complete")
			m.uploadMu.Lock()
			fname := m.uploadNames[uploadID]
			m.uploadMu.Unlock()
			if fname == "" {
				fname = "test-" + uploadID + ".png"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url": "https://dnznrvs05pmza.cloudfront.net/" + fname,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/datasets":
			atomic.AddInt64(&m.datasetCount, 1)
			if m.datasetStatus != 0 {
				w.WriteHeader(m.datasetStatus)
				_, _ = w.Write([]byte(`{"error":"dataset error"}`))
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			uid, _ := body["uploadId"].(string)
			m.uploadMu.Lock()
			m.datasetBodies = append(m.datasetBodies, body)
			m.uploadMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"dataset": map[string]any{
					"id": "dataset-" + uid,
				},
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
	require.Equal(t, "https://dnznrvs05pmza.cloudfront.net/input.png", opts["init_image"])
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

func TestWebRunwayAdapter_LoginSuccessAndErrorSanitization(t *testing.T) {
	// JWT payload: {"id":99001122,"email":"user@example.test","exp":1900000000}
	fakeJWT := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpZCI6OTkwMDExMjIsImVtYWlsIjoidXNlckBleGFtcGxlLnRlc3QiLCJleHAiOjE5MDAwMDAwMDB9.sig"
	var sawLoginBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/login":
			sawLoginBody = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&sawLoginBody)
			if sawLoginBody["password"] != "super-secret-pass" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid credentials","password":"super-secret-pass"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"token": fakeJWT})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/teams":
			if r.Header.Get("Authorization") != "Bearer "+fakeJWT {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"teams": []map[string]any{
					{
						"id":             99001122,
						"username":       "demo_user",
						"teamName":       "Demo Workspace",
						"email":          "user@example.test",
						"currentPlan":    "max-9.5k-monthly",
						"planExpiration": "2027-01-09T05:17:14.000Z",
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/profile/features":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"features": map[string]any{
					"permitted": map[string]any{"numPlanCredits": 9500},
					"used":      map[string]any{"numPlanCredits": 680},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := NewWebRunwayAdapter()
	adapter.baseURL = srv.URL

	// 1. Email login succeeds and loads workspaces + remaining credits
	res, err := adapter.Login(context.Background(), nil, "", "user@example.test", "super-secret-pass")
	require.NoError(t, err)
	require.Equal(t, "user@example.test", sawLoginBody["email"])
	require.Nil(t, sawLoginBody["username"])
	require.Equal(t, fakeJWT, res.AccessToken)
	require.NotNil(t, res.ExpiresAt)
	require.Equal(t, int64(1900000000), *res.ExpiresAt)
	require.Equal(t, "99001122", res.UserID)
	require.Equal(t, "demo_user", res.Username)
	require.Len(t, res.Teams, 1)
	require.Equal(t, "99001122", res.Teams[0].ID)
	require.Equal(t, "Demo Workspace", res.Teams[0].TeamName)
	require.Equal(t, "max-9.5k-monthly", res.Teams[0].CurrentPlan)
	require.NotNil(t, res.Teams[0].CreditsRemaining)
	require.Equal(t, 8820, *res.Teams[0].CreditsRemaining)

	// 2. Username login populates "username" field
	_, err = adapter.Login(context.Background(), nil, "", "demo_user", "super-secret-pass")
	require.NoError(t, err)
	require.Equal(t, "demo_user", sawLoginBody["username"])
	require.Nil(t, sawLoginBody["email"])

	// 3. Invalid password returns sanitized error without leaking secret
	_, err = adapter.Login(context.Background(), nil, "", "user@example.test", "wrong-secret-pass-xyz")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "wrong-secret-pass-xyz")
	require.NotContains(t, err.Error(), "super-secret-pass")
}

func TestParseRunwayRequest_OpenAIVideosCompatAndCodexManifest(t *testing.T) {
	req, err := ParseRunwayRequest([]byte(`{
		"model": "xai_video_generation_1_5_lite",
		"prompt": "A paper boat floating on calm water",
		"seconds": "3",
		"size": "854x480",
		"input_reference": "https://example.com/frame.png"
	}`))
	require.NoError(t, err)
	require.Equal(t, RunwayModelXAIVideo15Lite, req.Model)
	require.Equal(t, 3, req.DurationSeconds)
	require.Equal(t, "480p", req.Resolution)
	require.Equal(t, "16:9", req.Ratio)
	require.Equal(t, "https://example.com/frame.png", req.ImageURL)

	// Codex models manifest must retain Runway video models and advertise image input for I2V models.
	filtered := FilterCodexModelIDsForGroup([]string{RunwayModelSeedance25, RunwayModelGen45, RunwayModelXAIVideo15Lite}, nil)
	require.Len(t, filtered, 3)

	manifestBytes, err := BuildCodexModelsManifest(filtered)
	require.NoError(t, err)
	var manifest struct {
		Models []struct {
			Slug            string   `json:"slug"`
			DisplayName     string   `json:"display_name"`
			Description     string   `json:"description"`
			InputModalities []string `json:"input_modalities"`
		} `json:"models"`
	}
	require.NoError(t, json.Unmarshal(manifestBytes, &manifest))
	require.Len(t, manifest.Models, 3)
	require.Equal(t, RunwayModelSeedance25, manifest.Models[0].Slug)
	require.Contains(t, manifest.Models[0].DisplayName, "Video")
	require.Contains(t, manifest.Models[0].InputModalities, "image")
}

func TestExtractRunwayToken_FormatsAndSanitization(t *testing.T) {
	// Payload: {"id":99001122,"email":"sso@example.test","exp":1900000000}
	fakeJWT := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpZCI6OTkwMDExMjIsImVtYWlsIjoic3NvQGV4YW1wbGUudGVzdCIsImV4cCI6MTkwMDAwMDAwMH0.sig1234567890"

	// 1. Plain JWT
	got, err := ExtractRunwayToken(fakeJWT)
	require.NoError(t, err)
	require.Equal(t, fakeJWT, got)

	// 2. Authorization Bearer header
	got, err = ExtractRunwayToken("Authorization: Bearer " + fakeJWT)
	require.NoError(t, err)
	require.Equal(t, fakeJWT, got)

	// 3. Copy as cURL snippet
	curlSnippet := `curl 'https://api.runwayml.com/v1/teams' -H 'authorization: Bearer ` + fakeJWT + `' -H 'origin: https://app.runwayml.com'`
	got, err = ExtractRunwayToken(curlSnippet)
	require.NoError(t, err)
	require.Equal(t, fakeJWT, got)

	// 4. JSON blob
	got, err = ExtractRunwayToken(`{"token":"` + fakeJWT + `"}`)
	require.NoError(t, err)
	require.Equal(t, fakeJWT, got)

	// 5. Invalid input must not echo raw secret
	_, err = ExtractRunwayToken("not-a-valid-secret-value-xyz")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "not-a-valid-secret-value-xyz")
}

func TestWebRunwayAdapter_InspectToken_MultiWorkspaceAndValidation(t *testing.T) {
	// Payload: {"id":99001122,"email":"sso@example.test","exp":1900000000}
	validJWT := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpZCI6OTkwMDExMjIsImVtYWlsIjoic3NvQGV4YW1wbGUudGVzdCIsImV4cCI6MTkwMDAwMDAwMH0.sig1234567890"
	// Payload: {"id":99001122,"email":"sso@example.test","exp":1000000000} (expired)
	expiredJWT := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpZCI6OTkwMDExMjIsImVtYWlsIjoic3NvQGV4YW1wbGUudGVzdCIsImV4cCI6MTAwMDAwMDAwMH0.sig1234567890"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer "+validJWT {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/teams":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"teams": []map[string]any{
					{
						"id":          99001122,
						"teamName":    "Personal Free",
						"currentPlan": "free",
					},
					{
						"id":             88005566,
						"teamName":       "Studio Paid",
						"currentPlan":    "unlimited-monthly",
						"planExpiration": "2027-01-01T00:00:00.000Z",
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/profile/features":
			teamID := r.URL.Query().Get("asTeamId")
			if teamID == "88005566" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"features": map[string]any{
						"permitted": map[string]any{"numPlanCredits": 9500},
						"used":      map[string]any{"numPlanCredits": 500},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"features": map[string]any{
					"permitted": map[string]any{"numPlanCredits": 125},
					"used":      map[string]any{"numPlanCredits": 125},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := NewWebRunwayAdapter()
	adapter.baseURL = srv.URL

	// 1. Inspect via cURL returns all workspaces and their credits
	res, err := adapter.InspectToken(context.Background(), nil, "", "curl 'https://api.runwayml.com/v1/teams' -H 'authorization: Bearer "+validJWT+"'")
	require.NoError(t, err)
	require.Equal(t, validJWT, res.AccessToken)
	require.Len(t, res.Teams, 2)
	require.Equal(t, "99001122", res.Teams[0].ID)
	require.Equal(t, 0, *res.Teams[0].CreditsRemaining)
	require.Equal(t, "88005566", res.Teams[1].ID)
	require.Equal(t, 9000, *res.Teams[1].CreditsRemaining)
	require.Equal(t, 9500, *res.Teams[1].CreditsPermitted)
	require.Empty(t, res.Warnings)

	// 2. Expired JWT is rejected immediately before upstream call
	_, err = adapter.InspectToken(context.Background(), nil, "", expiredJWT)
	require.Error(t, err)
	require.Contains(t, strings.ToLower(err.Error()), "expired")

	// 3. ValidateRunwayAccount rejects expired JWT and NormalizeRunwayCredentials syncs expires_at
	err = ValidateRunwayAccount(PlatformRunway, AccountTypeSession, map[string]any{
		"access_token": expiredJWT,
		"team_id":      "99001122",
	})
	require.Error(t, err)
	require.Contains(t, strings.ToLower(err.Error()), "expired")

	creds := map[string]any{
		"access_token": validJWT,
		"team_id":      "88005566",
	}
	NormalizeRunwayCredentials(creds)
	require.Equal(t, "88005566", creds["workspace_id"])
	require.Equal(t, int64(1900000000), creds["expires_at"])

	// 4. ValidateRunwayAccountForUpdate allows non-token edits (status/proxy/notes) on expired accounts,
	// while still rejecting an expired JWT when a new access_token is submitted.
	err = ValidateRunwayAccountForUpdate(PlatformRunway, AccountTypeSession, map[string]any{
		"access_token": expiredJWT,
		"team_id":      "99001122",
	}, false)
	require.NoError(t, err)
	err = ValidateRunwayAccountForUpdate(PlatformRunway, AccountTypeSession, map[string]any{
		"access_token": expiredJWT,
		"team_id":      "99001122",
	}, true)
	require.Error(t, err)

	// 5. ExtractRunwayToken prefers valid Authorization: Bearer JWT over earlier expired/cookie JWTs.
	mixedCurl := `curl 'https://api.runwayml.com/v1/teams' -H 'cookie: old=` + expiredJWT + `' -H 'authorization: Bearer ` + validJWT + `'`
	extracted, err := ExtractRunwayToken(mixedCurl)
	require.NoError(t, err)
	require.Equal(t, validJWT, extracted)

	// 6. InspectTokenForWorkspace probes a bound workspace explicitly even if /v1/teams omits it.
	resMissing, err := adapter.InspectTokenForWorkspace(context.Background(), nil, "", validJWT, "77777777")
	require.NoError(t, err)
	require.Equal(t, "77777777", resMissing.Teams[0].ID)
	require.NotEmpty(t, resMissing.Warnings)
}

func TestWebRunwayAdapterMultiReferenceImagesAndKeyframes(t *testing.T) {
	const tinyPNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="

	// Local test server serving a 1x1 PNG over HTTP (only enabled via allowLocalImageFetch in unit test).
	imgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{
			0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
			0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
			0x08, 0x04, 0x00, 0x00, 0x00, 0xb5, 0x1c, 0x0c, 0x02, 0x00, 0x00, 0x00,
			0x0b, 0x49, 0x44, 0x41, 0x54, 0x78, 0xda, 0x63, 0x64, 0x60, 0x00, 0x00,
			0x00, 0x06, 0x00, 0x02, 0x30, 0x81, 0xd0, 0x2f, 0x00, 0x00, 0x00, 0x00,
			0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
		})
	}))
	defer imgSrv.Close()

	// 1) Seedance 2.5 with 3 ordered reference_images (@图片1/@图片2/@图片3) — dataURL + URL + object.
	t.Run("seedance_2_5_multi_reference_ordered_and_dataset_registered", func(t *testing.T) {
		m := newMockRunwayWeb(t)
		a := newTestWebRunwayAdapter(m)
		a.allowLocalImageFetch = true

		rawBody := fmt.Sprintf(`{
			"model": "seedance-2-5",
			"prompt": "@图片1 为面部，@图片2 为三视图，@图片3 为场景",
			"duration": 10,
			"resolution": "720p",
			"ratio": "16:9",
			"reference_images": [
				%q,
				%q,
				{"url": %q}
			]
		}`, tinyPNG, imgSrv.URL+"/sheet.png", tinyPNG)

		req, err := ParseRunwayRequest([]byte(rawBody))
		require.NoError(t, err)
		require.Len(t, req.ReferenceImages, 3)

		task, err := a.CreateTask(context.Background(), testRunwaySession(), req)
		require.NoError(t, err)
		require.Equal(t, RunwayModelSeedance25, task.Model)
		require.EqualValues(t, 3, atomic.LoadInt64(&m.uploadCount))
		require.EqualValues(t, 3, atomic.LoadInt64(&m.datasetCount))

		opts := m.createTaskBody["options"].(map[string]any)
		require.Equal(t, "@图片1 为面部，@图片2 为三视图，@图片3 为场景", opts["textPrompt"])
		refs := opts["referenceImages"].([]any)
		require.Len(t, refs, 3)
		for idx, itemRaw := range refs {
			item := itemRaw.(map[string]any)
			expectedURL := fmt.Sprintf("https://dnznrvs05pmza.cloudfront.net/ref_%d.png", idx+1)
			require.Equal(t, expectedURL, item["url"], "reference order must stay 1-to-1 with @图片%d", idx+1)
			require.True(t, strings.HasPrefix(item["assetId"].(string), "dataset-upload-"))
			_, hasType := item["type"]
			require.False(t, hasType, "multi-image reference must NOT carry a type field")
		}
	})

	// 2) Seedance 2.5 first_frame + end_frame (keyframe mode) and mutual exclusion with reference_images.
	t.Run("seedance_2_5_keyframes_and_mutual_exclusion", func(t *testing.T) {
		m := newMockRunwayWeb(t)
		a := newTestWebRunwayAdapter(m)

		req, err := ParseRunwayRequest([]byte(fmt.Sprintf(`{
			"model": "seedance-2-5",
			"prompt": "Smooth morph from start to end",
			"first_frame": %q,
			"end_frame": %q
		}`, tinyPNG, tinyPNG)))
		require.NoError(t, err)
		_, err = a.CreateTask(context.Background(), testRunwaySession(), req)
		require.NoError(t, err)
		opts := m.createTaskBody["options"].(map[string]any)
		refs := opts["referenceImages"].([]any)
		require.Len(t, refs, 2)
		require.Equal(t, "first_frame", refs[0].(map[string]any)["type"])
		require.Equal(t, "end_frame", refs[1].(map[string]any)["type"])

		// Combining first_frame with reference_images must be rejected before touching upstream.
		_, err = ParseRunwayRequest([]byte(fmt.Sprintf(`{
			"model": "seedance-2-5",
			"prompt": "Invalid combo",
			"first_frame": %q,
			"reference_images": [%q]
		}`, tinyPNG, tinyPNG)))
		require.ErrorContains(t, err, "cannot be combined")

		// End frame without first frame must be rejected for Seedance 2.5.
		_, err = ParseRunwayRequest([]byte(fmt.Sprintf(`{
			"model": "seedance-2-5",
			"prompt": "End frame only",
			"end_frame": %q
		}`, tinyPNG)))
		require.ErrorContains(t, err, "requires a first frame")
	})

	// 3) Kling 4.0 uses `last_frame` wire type and allows combining frames + references (total <= 10).
	t.Run("kling_4_last_frame_and_omni_combo", func(t *testing.T) {
		m := newMockRunwayWeb(t)
		a := newTestWebRunwayAdapter(m)

		req, err := ParseRunwayRequest([]byte(fmt.Sprintf(`{
			"model": "kling_4",
			"prompt": "Character walks through scene",
			"first_frame": %q,
			"last_frame": %q,
			"reference_images": [%q, %q]
		}`, tinyPNG, tinyPNG, tinyPNG, tinyPNG)))
		require.NoError(t, err)
		_, err = a.CreateTask(context.Background(), testRunwaySession(), req)
		require.NoError(t, err)

		opts := m.createTaskBody["options"].(map[string]any)
		refs := opts["referenceImages"].([]any)
		require.Len(t, refs, 4)
		require.Equal(t, "first_frame", refs[0].(map[string]any)["type"])
		require.Equal(t, "last_frame", refs[1].(map[string]any)["type"])
		_, hasType2 := refs[2].(map[string]any)["type"]
		require.False(t, hasType2)
		_, hasType3 := refs[3].(map[string]any)["type"]
		require.False(t, hasType3)
	})

	// 4) Kling 4.0 Flash supports startFrame + untyped referenceImages with aspectRatio.
	t.Run("kling_4_flash_start_frame_and_references", func(t *testing.T) {
		m := newMockRunwayWeb(t)
		a := newTestWebRunwayAdapter(m)
		req, err := ParseRunwayRequest([]byte(fmt.Sprintf(`{
			"model": "kling_4_flash",
			"prompt": "Omni shot",
			"first_frame": %q,
			"reference_images": [%q]
		}`, tinyPNG, tinyPNG)))
		require.NoError(t, err)
		_, err = a.CreateTask(context.Background(), testRunwaySession(), req)
		require.NoError(t, err)

		opts := m.createTaskBody["options"].(map[string]any)
		require.NotNil(t, opts["startFrame"])
		require.Equal(t, "16:9", opts["aspectRatio"])
		refs := opts["referenceImages"].([]any)
		require.Len(t, refs, 1)
		_, hasType := refs[0].(map[string]any)["type"]
		require.False(t, hasType)
	})

	// 5) Veo 3.1 startFrame + endFrame; MiniMax H3 width/height metadata; Grok 1.5 reference tag; HappyWan multi-ref.
	t.Run("veo_minimax_grok_happywan_reference_modes", func(t *testing.T) {
		// Veo 3.1
		m1 := newMockRunwayWeb(t)
		a1 := newTestWebRunwayAdapter(m1)
		veoReq, err := ParseRunwayRequest([]byte(fmt.Sprintf(`{
			"model": "veo3_1",
			"prompt": "Pan from dawn to dusk",
			"first_frame": %q,
			"end_frame": %q
		}`, tinyPNG, tinyPNG)))
		require.NoError(t, err)
		_, err = a1.CreateTask(context.Background(), testRunwaySession(), veoReq)
		require.NoError(t, err)
		veoOpts := m1.createTaskBody["options"].(map[string]any)
		require.NotNil(t, veoOpts["startFrame"])
		require.NotNil(t, veoOpts["endFrame"])

		// MiniMax H3 includes decoded image width/height
		m2 := newMockRunwayWeb(t)
		a2 := newTestWebRunwayAdapter(m2)
		mmReq, err := ParseRunwayRequest([]byte(fmt.Sprintf(`{
			"model": "minimax_hailuo_3_0",
			"prompt": "Studio character showcase",
			"reference_images": [%q, %q]
		}`, tinyPNG, tinyPNG)))
		require.NoError(t, err)
		_, err = a2.CreateTask(context.Background(), testRunwaySession(), mmReq)
		require.NoError(t, err)
		mmRefs := m2.createTaskBody["options"].(map[string]any)["referenceImages"].([]any)
		require.Len(t, mmRefs, 2)
		require.Equal(t, float64(1), mmRefs[0].(map[string]any)["width"])
		require.Equal(t, float64(1), mmRefs[0].(map[string]any)["height"])

		// Grok Imagine 1.5 preserves optional reference tag
		m3 := newMockRunwayWeb(t)
		a3 := newTestWebRunwayAdapter(m3)
		grokReq, err := ParseRunwayRequest([]byte(fmt.Sprintf(`{
			"model": "xai_video_generation_1_5",
			"prompt": "Action scene",
			"reference_images": [{"url": %q, "tag": "hero"}]
		}`, tinyPNG)))
		require.NoError(t, err)
		_, err = a3.CreateTask(context.Background(), testRunwaySession(), grokReq)
		require.NoError(t, err)
		grokRefs := m3.createTaskBody["options"].(map[string]any)["referenceImages"].([]any)
		require.Len(t, grokRefs, 1)
		require.Equal(t, "hero", grokRefs[0].(map[string]any)["tag"])

		// HappyWan multi-reference
		m4 := newMockRunwayWeb(t)
		a4 := newTestWebRunwayAdapter(m4)
		hwReq, err := ParseRunwayRequest([]byte(fmt.Sprintf(`{
			"model": "happywan",
			"prompt": "@图片1 dancing in @图片2",
			"reference_images": [%q, %q]
		}`, tinyPNG, tinyPNG)))
		require.NoError(t, err)
		_, err = a4.CreateTask(context.Background(), testRunwaySession(), hwReq)
		require.NoError(t, err)
		hwRefs := m4.createTaskBody["options"].(map[string]any)["referenceImages"].([]any)
		require.Len(t, hwRefs, 2)
		_, hasType := hwRefs[0].(map[string]any)["type"]
		require.False(t, hasType)
	})

	// 6) Unsupported models reject reference_images / end_frame cleanly; max count enforced.
	t.Run("unsupported_models_and_max_reference_limits", func(t *testing.T) {
		_, err := ParseRunwayRequest([]byte(fmt.Sprintf(`{"model":"gen4_turbo","prompt":"x","reference_images":[%q]}`, tinyPNG)))
		require.ErrorContains(t, err, "does not support reference_images")

		_, err = ParseRunwayRequest([]byte(fmt.Sprintf(`{"model":"gen4_turbo","prompt":"x","first_frame":%q,"end_frame":%q}`, tinyPNG, tinyPNG)))
		require.ErrorContains(t, err, "does not support end_frame")

		_, err = ParseRunwayRequest([]byte(fmt.Sprintf(`{"model":"ltx_2_5_pro","prompt":"x","reference_images":[%q]}`, tinyPNG)))
		require.ErrorContains(t, err, "does not support reference_images")

		// Gemini Omni 1.2 max is 5; 6 must fail.
		six := make([]string, 6)
		for i := range six {
			six[i] = tinyPNG
		}
		b, _ := json.Marshal(map[string]any{
			"model":            "gemini_omni_1_2_flash",
			"prompt":           "test",
			"reference_images": six,
		})
		_, err = ParseRunwayRequest(b)
		require.ErrorContains(t, err, "at most 5 reference images")
	})

	// 7) Dataset registration 404 gracefully falls back to uploadId; 401 fails immediately; bad image marks job failed (refundable).
	t.Run("dataset_fallback_auth_error_and_refundable_image_failure", func(t *testing.T) {
		mFallback := newMockRunwayWeb(t)
		mFallback.datasetStatus = http.StatusNotFound
		aFallback := newTestWebRunwayAdapter(mFallback)
		req, err := ParseRunwayRequest([]byte(fmt.Sprintf(`{"model":"seedance-2-5","prompt":"x","reference_images":[%q]}`, tinyPNG)))
		require.NoError(t, err)
		_, err = aFallback.CreateTask(context.Background(), testRunwaySession(), req)
		require.NoError(t, err)
		refs := mFallback.createTaskBody["options"].(map[string]any)["referenceImages"].([]any)
		require.Equal(t, "upload-1", refs[0].(map[string]any)["assetId"])

		mAuth := newMockRunwayWeb(t)
		mAuth.datasetStatus = http.StatusUnauthorized
		aAuth := newTestWebRunwayAdapter(mAuth)
		_, err = aAuth.CreateTask(context.Background(), testRunwaySession(), req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "401")

		// Bad image fetch yields non-ambiguous RunwayHTTPError so job immediately moves to failed (refundable).
		mBad := newMockRunwayWeb(t)
		aBad := newTestWebRunwayAdapter(mBad)
		badReq, err := ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"x","reference_images":["http://127.0.0.1:9999/blocked.png"]}`))
		require.NoError(t, err)
		_, err = aBad.CreateTask(context.Background(), testRunwaySession(), badReq)
		require.Error(t, err)
		job := &RunwayVideoJob{}
		job.recordSubmissionError(err)
		require.Equal(t, "failed", job.Status)
		require.Equal(t, "upstream_rejected", job.Failure)
	})
}

func TestRunwayLongMultilineTaskNameTruncationAndUpstreamErrorSummary(t *testing.T) {
	// 1. Long multi-line Chinese prompt: options.name must be single-line & bounded while textPrompt stays verbatim.
	longPrompt := "使用 Seedance 2.5 真人探房·首镜口播模式。\n\n开场口播：\n【光明中心199W大三房\n可惜深圳的房子还是买早了\n就在光明中心\n总价只要199万\n轻松拿下精装大三房\n家门口就是我们沃尔玛商业中心\n走看房】\n\n第一镜由女主面对镜头自然说完全部文案，说完后转身引导摄影师进入房间。剩余全程禁止说话、旁白和说话口型，仅通过自然走动、回头、眼神和手势带领观众看房。1080P，9:16竖屏，无字幕，无背景音乐。"
	spec, ok := LookupRunwayModelSpec(RunwayModelSeedance25)
	require.True(t, ok)
	req := RunwayCreateRequest{
		Model:           RunwayModelSeedance25,
		Prompt:          longPrompt,
		DurationSeconds: 15,
		Resolution:      "1080p",
		Ratio:           "9:16",
	}
	_, opts, err := BuildRunwayTaskPayload(spec, req, "ag-1", nil)
	require.NoError(t, err)
	nameStr, ok := opts["name"].(string)
	require.True(t, ok)
	require.NotContains(t, nameStr, "\n")
	require.LessOrEqual(t, len([]rune(nameStr)), 80)
	require.LessOrEqual(t, len(nameStr), 180)
	require.True(t, strings.HasPrefix(nameStr, "Seedance 2_5 - "))
	require.True(t, strings.HasSuffix(nameStr, "..."))
	require.Equal(t, longPrompt, opts["textPrompt"])

	// 2. Structured 400 validation error extraction scrubs JWTs, URLs, and emails.
	valBody := []byte(`{"error":{"code":"INVALID_INPUT","message":"Validation failed for user@example.com at https://secret.internal/x with eyJhbGciOiJIUzI1NiJ9.eyJpZCI6MX0.sig1234567890"},"issues":[{"path":["options","duration"],"message":"must be <= 10"}]}`)
	code, msg, insuff := extractRunwayUpstreamErrorSummary(http.StatusBadRequest, valBody)
	require.Equal(t, "validation_error", code)
	require.False(t, insuff)
	require.Contains(t, msg, "options.duration: must be <= 10")
	require.NotContains(t, msg, "user@example.com")
	require.NotContains(t, msg, "https://secret.internal")
	require.NotContains(t, msg, "eyJhbGciOiJIUzI1NiJ9")

	// 3. Structured 400 insufficient credits classification + job failure mapping.
	credBody := []byte(`{"error":"Not enough credits to run this task"}`)
	code, msg, insuff = extractRunwayUpstreamErrorSummary(http.StatusBadRequest, credBody)
	require.Equal(t, "insufficient_credits", code)
	require.True(t, insuff)
	require.Contains(t, strings.ToLower(msg), "not enough credits")

	job := &RunwayVideoJob{}
	job.recordSubmissionError(&RunwayHTTPError{
		Stage:               "submit_task",
		Status:              http.StatusBadRequest,
		InsufficientCredits: true,
		UpstreamCode:        "insufficient_credits",
		UpstreamMessage:     msg,
	})
	require.Equal(t, "failed", job.Status)
	require.Equal(t, "upstream_insufficient_credits", job.Failure)
	require.Equal(t, &runwaySubmissionError{Stage: "submit_task", HTTPStatus: http.StatusBadRequest, Code: "insufficient_credits"}, job.Public()["submission_error"])

	// 4. Cached credits helper reads float64 / int / json.Number cleanly.
	credits, found := runwayAccountCachedCredits(&Account{
		Extra: map[string]any{
			RunwayMetadataExtraKey: map[string]any{"credits_remaining": float64(680)},
		},
	})
	require.True(t, found)
	require.Equal(t, 680, credits)
	_, found = runwayAccountCachedCredits(&Account{})
	require.False(t, found)
}

func TestRunwayRound1SanitizationSeedCooldownAndPlanCredits(t *testing.T) {
	// 1. Control chars & zero-width spaces are stripped from options.name; empty prefix has no leading dash.
	gotName := runwayTaskDisplayName("Seedance 2_5", "hello\x00\u200b\x1b[31m\nworld")
	require.Equal(t, "Seedance 2_5 - hello [31m world", gotName)
	require.Equal(t, "plain prompt", runwayTaskDisplayName("", "plain\t\nprompt"))
	require.Equal(t, "Runway Video", runwayTaskDisplayName("", "\x00\n\t"))

	// 2. Seed strict validation in ParseRunwayRequest & OutputFormat normalization in ValidateRunwayCreateRequest.
	validReq, err := ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"ocean","seed":"42"}`))
	require.NoError(t, err)
	require.NotNil(t, validReq.Seed)
	require.Equal(t, int64(42), *validReq.Seed)
	_, err = ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"ocean","seed":-1}`))
	require.Error(t, err)
	_, err = ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"ocean","seed":12.5}`))
	require.Error(t, err)
	_, err = ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"ocean","seed":"not-a-num"}`))
	require.Error(t, err)
	directReq := RunwayCreateRequest{Model: RunwayModelSeedance25, Prompt: "ocean", OutputFormat: " MP4 "}
	_, err = ValidateRunwayCreateRequest(&directReq)
	require.NoError(t, err)
	require.Equal(t, "mp4", directReq.OutputFormat)

	// 3. NestJS array message, Zod fieldErrors, "plan credits" wording, and Bearer/sk- redaction.
	nestBody := []byte(`{"message":["duration must not be greater than 10","Bearer secretToken123456 sk-abcdef1234567890"],"fieldErrors":{"options.name":["Too long"]}}`)
	code, msg, insuff := extractRunwayUpstreamErrorSummary(http.StatusBadRequest, nestBody)
	require.Equal(t, "validation_error", code)
	require.False(t, insuff)
	require.Contains(t, msg, "duration must not be greater than 10")
	require.Contains(t, msg, "options.name: Too long")
	require.NotContains(t, msg, "secretToken123456")
	require.NotContains(t, msg, "sk-abcdef1234567890")

	planCredBody := []byte(`{"code":"INSUFFICIENT_PLAN_CREDITS","error":"Insufficient plan credits for this generation"}`)
	code, _, insuff = extractRunwayUpstreamErrorSummary(http.StatusBadRequest, planCredBody)
	require.Equal(t, "insufficient_credits", code)
	require.True(t, insuff)

	// 4. Non-ambiguous HTTP 400 on /v1/tasks must NOT lock workspace into 30s cooldown, while success MUST.
	var taskAttempts int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/sessions":
			_, _ = w.Write([]byte(`{"id":"sess-cd"}`))
		case strings.HasSuffix(r.URL.Path, "/assetGroup"):
			_, _ = w.Write([]byte(`{"id":"ag-cd"}`))
		case r.URL.Path == "/v1/tasks":
			attempt := atomic.AddInt64(&taskAttempts, 1)
			if attempt == 1 {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"Insufficient plan credits"}`))
				return
			}
			_, _ = w.Write([]byte(`{"task":{"id":"task-ok","status":"PENDING","options":{"duration":5}}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := NewWebRunwayAdapter()
	adapter.baseURL = srv.URL
	adapter.createInterval = 30 * time.Second

	// Attempt 1 fails with 400 -> no cooldown lock.
	_, err = adapter.CreateTask(context.Background(), testRunwaySession(), RunwayCreateRequest{
		Model: RunwayModelSeedance25, Prompt: "test1", DurationSeconds: 5,
	})
	var httpErr *RunwayHTTPError
	require.ErrorAs(t, err, &httpErr)
	require.Equal(t, http.StatusBadRequest, httpErr.Status)
	require.True(t, httpErr.InsufficientCredits)

	// Attempt 2 runs immediately without hitting workspace_cooldown and succeeds.
	task, err := adapter.CreateTask(context.Background(), testRunwaySession(), RunwayCreateRequest{
		Model: RunwayModelSeedance25, Prompt: "test2", DurationSeconds: 5,
	})
	require.NoError(t, err)
	require.Equal(t, "task-ok", task.ID)

	// Attempt 3 immediately after a succeeded submission MUST hit workspace_cooldown (429).
	_, err = adapter.CreateTask(context.Background(), testRunwaySession(), RunwayCreateRequest{
		Model: RunwayModelSeedance25, Prompt: "test3", DurationSeconds: 5,
	})
	require.ErrorAs(t, err, &httpErr)
	require.Equal(t, "workspace_cooldown", httpErr.Stage)
	require.Equal(t, http.StatusTooManyRequests, httpErr.Status)
}
