package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"runway-gateway/internal/adapter"
	"runway-gateway/internal/store"
)

func newTestServer() *Server {
	return &Server{
		Adapter: &adapter.FakeAdapter{},
		Session: adapter.Session{AccessToken: "PLACEHOLDER_ACCESS_TOKEN", TeamID: "PLACEHOLDER_TEAM_ID"},
		Store:   store.New(),
		APIKey:  "test-key",
	}
}

func TestGatewayFullFlowFakeAdapter(t *testing.T) {
	srv := newTestServer()
	// 未带 Key → 401。
	req := httptest.NewRequest(http.MethodPost, "/v1/text_to_video", strings.NewReader(`{"model":"gen4_turbo","prompt_text":"海浪","duration":5}`))
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("no key: got %d, want 401", w.Code)
	}
	// 创建：返回 runway:fake-task-1，创建不扣费。
	req = httptest.NewRequest(http.MethodPost, "/v1/text_to_video", strings.NewReader(`{"model":"gen4_turbo","prompt_text":"海浪","duration":5}`))
	req.Header.Set("Authorization", "Bearer test-key")
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create: got %d body %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "runway:fake-task-1") {
		t.Fatalf("create body missing task key: %s", w.Body.String())
	}
	// 查询：succeeded，首次扣 25 credits（5 秒 Turbo）。
	req = httptest.NewRequest(http.MethodGet, "/v1/tasks/fake-task-1", nil)
	req.Header.Set("Authorization", "Bearer test-key")
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"credits_charged":25`) {
		t.Fatalf("status: got %d body %s", w.Code, w.Body.String())
	}
	// 重复查询：不再重复扣费。
	req = httptest.NewRequest(http.MethodGet, "/v1/tasks/fake-task-1", nil)
	req.Header.Set("Authorization", "Bearer test-key")
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if strings.Contains(w.Body.String(), "credits_charged") {
		t.Fatalf("second poll must not bill again: %s", w.Body.String())
	}
	// 未知 Key 查询：401，同样不泄露存在性（任务是否存在不因鉴权失败而透露）。
	req = httptest.NewRequest(http.MethodGet, "/v1/tasks/fake-task-1", nil)
	req.Header.Set("Authorization", "Bearer other-key")
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("other key: got %d, want 401", w.Code)
	}
	// 不存在的任务：404。
	req = httptest.NewRequest(http.MethodGet, "/v1/tasks/no-such-task", nil)
	req.Header.Set("Authorization", "Bearer test-key")
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing task: got %d, want 404", w.Code)
	}
}

func TestGatewayRejectsBadRequests(t *testing.T) {
	srv := newTestServer()
	for _, body := range []string{
		`{"model":"nope","prompt_text":"x"}`,
		`{"model":"gen4.5","prompt_text":"x","duration":30}`,
		`{"model":"gen4.5"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/v1/text_to_video", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer test-key")
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("body %s: got %d, want 400", body, w.Code)
		}
	}
}
