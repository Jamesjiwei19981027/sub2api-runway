package adapter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// mockUpstream 模拟 api.runwayml.com（只用于测试，不触真实网络）。
type mockUpstream struct {
	mu            sync.Mutex
	hits          map[string]int
	taskBodies    []map[string]any
	headers       []http.Header
	pollCount     int
	sessionsCode  int
	featuresBody  string
	taskIDCounter int
}

func newMockUpstream() *mockUpstream {
	return &mockUpstream{
		hits:         make(map[string]int),
		sessionsCode: http.StatusOK,
		featuresBody: `{"features":{"permitted":{"numPlanCredits":9500},"used":{"numPlanCredits":2894}}}`,
	}
}

func (m *mockUpstream) hit(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hits[key]++
}

func (m *mockUpstream) count(key string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hits[key]
}

func (m *mockUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.headers = append(m.headers, r.Header.Clone())
	m.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	writeJSON := func(v string) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(v))
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions":
		m.hit("sessions")
		if m.sessionsCode != http.StatusOK {
			w.WriteHeader(m.sessionsCode)
			writeJSON(`{"error":"unauthorized"}`)
			return
		}
		writeJSON(`{"session":{"id":"sess-1"}}`)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/sessions/") && strings.HasSuffix(r.URL.Path, "/assetGroup"):
		m.hit("assetGroup")
		writeJSON(`{"assetGroup":{"id":"ag-1"}}`)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/tasks":
		m.hit("tasks-create")
		var decoded map[string]any
		_ = json.Unmarshal(body, &decoded)
		m.mu.Lock()
		m.taskBodies = append(m.taskBodies, decoded)
		m.taskIDCounter++
		id := "task-1"
		if m.taskIDCounter > 1 {
			id = "task-2"
		}
		m.mu.Unlock()
		writeJSON(`{"task":{"id":"` + id + `","status":"PENDING"}}`)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/tasks/"):
		m.hit("tasks-get")
		m.mu.Lock()
		m.pollCount++
		n := m.pollCount
		m.mu.Unlock()
		if n == 1 {
			writeJSON(`{"task":{"id":"task-1","status":"PENDING","taskType":"seedance_2_5","options":{"duration":5}}}`)
		} else {
			writeJSON(`{"task":{"id":"task-1","status":"SUCCEEDED","taskType":"seedance_2_5","options":{"duration":5},"artifacts":[{"url":"https://example.com/seedance-output.mp4?_jwt=placeholder"}]}}`)
		}
	case r.Method == http.MethodGet && r.URL.Path == "/v1/profile/features":
		m.hit("features")
		writeJSON(m.featuresBody)
	default:
		m.hit("unknown:" + r.Method + " " + r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
		writeJSON(`{"error":"not_found"}`)
	}
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func testSession() Session {
	return Session{AccessToken: "test-token", TeamID: "team-1"}
}

func TestWebAdapterCreateAndPoll(t *testing.T) {
	mock := newMockUpstream()
	srv := httptest.NewServer(mock)
	defer srv.Close()
	a := NewWebAdapter(srv.Client(), srv.URL)

	task, err := a.CreateTask(context.Background(), testSession(), CreateRequest{
		Model: "seedance-2-5", Prompt: "海浪轻轻拍打沙滩", DurationSeconds: 5, Ratio: "16:9", Resolution: "720p",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if task.ID != "task-1" || task.Status != "queued" {
		t.Fatalf("CreateTask: got %+v, want id=task-1 status=queued", task)
	}
	if mock.count("sessions") != 1 || mock.count("assetGroup") != 1 || mock.count("tasks-create") != 1 {
		t.Fatalf("upstream hits: sessions=%d assetGroup=%d tasks-create=%d",
			mock.count("sessions"), mock.count("assetGroup"), mock.count("tasks-create"))
	}
	if len(mock.taskBodies) != 1 {
		t.Fatalf("expected 1 captured task body, got %d", len(mock.taskBodies))
	}
	body := mock.taskBodies[0]
	if body["taskType"] != "seedance_2_5" {
		t.Fatalf("taskType: got %v", body["taskType"])
	}
	opts, _ := body["options"].(map[string]any)
	if opts == nil {
		t.Fatalf("task body has no options: %v", body)
	}
	if opts["textPrompt"] != "海浪轻轻拍打沙滩" || opts["duration"] != float64(5) ||
		opts["aspectRatio"] != "16:9" || opts["resolution"] != "720p" ||
		opts["generateAudio"] != true || opts["output_format"] != "mov" ||
		opts["creationSource"] != "tool-mode" || opts["assetGroupId"] != "ag-1" ||
		opts["name"] != "Seedance 2_5 - 海浪轻轻拍打沙滩" {
		t.Fatalf("unexpected options: %v", opts)
	}
	if body["asTeamId"] != "team-1" || body["sessionId"] != "sess-1" {
		t.Fatalf("unexpected asTeamId/sessionId: %v", body)
	}

	// 请求头：固定值齐全、无过期 version 头、两个 UUID 各自成形且实例内复用。
	if len(mock.headers) == 0 {
		t.Fatal("no headers captured")
	}
	clientIDs := map[string]bool{}
	vsIDs := map[string]bool{}
	for _, h := range mock.headers {
		if got := h.Get("Authorization"); got != "Bearer test-token" {
			t.Fatalf("Authorization: got %q", got)
		}
		if got := h.Get("Origin"); got != "https://app.runwayml.com" {
			t.Fatalf("Origin: got %q", got)
		}
		if got := h.Get("Referer"); got != "https://app.runwayml.com/" {
			t.Fatalf("Referer: got %q", got)
		}
		if got := h.Get("x-runway-workspace"); got != "team-1" {
			t.Fatalf("x-runway-workspace: got %q", got)
		}
		if got := h.Get("x-runway-source-application"); got != "web" {
			t.Fatalf("x-runway-source-application: got %q", got)
		}
		if h.Get("x-runway-source-application-version") != "" {
			t.Fatal("must not send x-runway-source-application-version")
		}
		if !uuidRe.MatchString(h.Get("x-runway-client-id")) {
			t.Fatalf("x-runway-client-id not a v4 UUID: %q", h.Get("x-runway-client-id"))
		}
		if !uuidRe.MatchString(h.Get("x-runway-vs-session-id")) {
			t.Fatalf("x-runway-vs-session-id not a v4 UUID: %q", h.Get("x-runway-vs-session-id"))
		}
		clientIDs[h.Get("x-runway-client-id")] = true
		vsIDs[h.Get("x-runway-vs-session-id")] = true
	}
	if len(clientIDs) != 1 || len(vsIDs) != 1 {
		t.Fatalf("UUIDs must be reused across the instance: clientIDs=%v vsIDs=%v", clientIDs, vsIDs)
	}
	for id := range clientIDs {
		for vs := range vsIDs {
			if id == vs {
				t.Fatal("client-id and vs-session-id must differ")
			}
		}
	}

	// 轮询：PENDING→queued，SUCCEEDED→succeeded 并取 artifacts[0].url。
	got, err := a.GetTask(context.Background(), testSession(), "task-1")
	if err != nil {
		t.Fatalf("GetTask poll 1: %v", err)
	}
	if got.Status != "queued" {
		t.Fatalf("poll 1: got status %q, want queued", got.Status)
	}
	got, err = a.GetTask(context.Background(), testSession(), "task-1")
	if err != nil {
		t.Fatalf("GetTask poll 2: %v", err)
	}
	if got.Status != "succeeded" || got.VideoURL != "https://example.com/seedance-output.mp4?_jwt=placeholder" {
		t.Fatalf("poll 2: got %+v", got)
	}
}

func TestWebAdapterRejectsUnknownModel(t *testing.T) {
	mock := newMockUpstream()
	srv := httptest.NewServer(mock)
	defer srv.Close()
	a := NewWebAdapter(srv.Client(), srv.URL)

	_, err := a.CreateTask(context.Background(), testSession(), CreateRequest{
		Model: "gen4_turbo", Prompt: "x", DurationSeconds: 5,
	})
	if err == nil {
		t.Fatal("gen4_turbo must be rejected")
	}
	if !errors.Is(err, ErrUnsupportedModel) && !strings.Contains(err.Error(), "only model seedance-2-5") {
		t.Fatalf("unexpected error: %v", err)
	}
	if total := mock.count("sessions") + mock.count("tasks-create"); total != 0 {
		t.Fatalf("rejected model must not hit upstream, hits=%d", total)
	}
}

func TestWebAdapterNoRetryOn401(t *testing.T) {
	mock := newMockUpstream()
	mock.sessionsCode = http.StatusUnauthorized
	srv := httptest.NewServer(mock)
	defer srv.Close()
	a := NewWebAdapter(srv.Client(), srv.URL)

	_, err := a.CreateTask(context.Background(), testSession(), CreateRequest{
		Model: "seedance-2-5", Prompt: "x", DurationSeconds: 5,
	})
	if err == nil {
		t.Fatal("401 must surface an error")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("error must mention HTTP 401: %v", err)
	}
	if strings.Contains(err.Error(), "test-token") {
		t.Fatalf("error must not echo the token: %v", err)
	}
	if got := mock.count("sessions"); got != 1 {
		t.Fatalf("sessions hit %d times, want exactly 1 (no retry)", got)
	}
}

func TestWebAdapterGetCredits(t *testing.T) {
	mock := newMockUpstream()
	srv := httptest.NewServer(mock)
	defer srv.Close()
	a := NewWebAdapter(srv.Client(), srv.URL)

	credits, err := a.GetCredits(context.Background(), testSession())
	if err != nil {
		t.Fatalf("GetCredits: %v", err)
	}
	if credits != 6606 {
		t.Fatalf("GetCredits: got %d, want 6606 (9500-2894)", credits)
	}
}

func TestWebAdapterDeleteUnsupported(t *testing.T) {
	mock := newMockUpstream()
	srv := httptest.NewServer(mock)
	defer srv.Close()
	a := NewWebAdapter(srv.Client(), srv.URL)

	err := a.DeleteTask(context.Background(), testSession(), "task-1")
	if !errors.Is(err, ErrDeleteUnsupported) {
		t.Fatalf("DeleteTask: got %v, want ErrDeleteUnsupported", err)
	}
	if total := mock.count("sessions") + mock.count("tasks-create") + mock.count("tasks-get"); total != 0 {
		t.Fatalf("DeleteTask must not hit upstream, hits=%d", total)
	}
}

func TestWebAdapterCreateInterval(t *testing.T) {
	mock := newMockUpstream()
	srv := httptest.NewServer(mock)
	defer srv.Close()
	a := NewWebAdapter(srv.Client(), srv.URL)
	a.createGap = 300 * time.Millisecond

	req := CreateRequest{Model: "seedance-2-5", Prompt: "x", DurationSeconds: 5}
	if _, err := a.CreateTask(context.Background(), testSession(), req); err != nil {
		t.Fatalf("first CreateTask: %v", err)
	}
	start := time.Now()
	if _, err := a.CreateTask(context.Background(), testSession(), req); err != nil {
		t.Fatalf("second CreateTask: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 250*time.Millisecond {
		t.Fatalf("second create waited only %v, want >=250ms (30s gap in production)", elapsed)
	}
}

func TestWebAdapterCreateIntervalCancelled(t *testing.T) {
	mock := newMockUpstream()
	srv := httptest.NewServer(mock)
	defer srv.Close()
	a := NewWebAdapter(srv.Client(), srv.URL)
	a.createGap = 30 * time.Second

	req := CreateRequest{Model: "seedance-2-5", Prompt: "x", DurationSeconds: 5}
	if _, err := a.CreateTask(context.Background(), testSession(), req); err != nil {
		t.Fatalf("first CreateTask: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := a.CreateTask(ctx, testSession(), req)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled wait: got %v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("cancelled wait took %v, want a fast return", elapsed)
	}
}

func TestCreditsForResolution(t *testing.T) {
	cases := []struct {
		model    string
		duration int
		res      string
		want     int
	}{
		{"seedance-2-5", 5, "720p", 150},
		{"seedance-2-5", 5, "", 150},
		{"seedance-2-5", 10, "720p", 300},
		{"seedance-2-5", 10, "1080p", 680},
		{"seedance-2-5", 5, "1080p", 340},
		{"seedance-2-5", 5, "4k", -1},
		{"seedance-2-5", 0, "720p", -1},
		{"seedance-2-5", 11, "720p", -1},
		{"gen4_turbo", 5, "720p", 25},
		{"gen4.5", 5, "720p", 60},
		{"nope", 5, "720p", -1},
	}
	for _, c := range cases {
		if got := CreditsForResolution(c.model, c.duration, c.res); got != c.want {
			t.Errorf("CreditsForResolution(%q,%d,%q) = %d, want %d", c.model, c.duration, c.res, got, c.want)
		}
	}
	// CreditsFor：Seedance 按 720p 默认档 30/s。
	if got := CreditsFor("seedance-2-5", 5); got != 150 {
		t.Errorf("CreditsFor(seedance-2-5, 5) = %d, want 150", got)
	}
	if got := CreditsPerSecond("seedance-2-5"); got != 30 {
		t.Errorf("CreditsPerSecond(seedance-2-5) = %d, want 30", got)
	}
}
