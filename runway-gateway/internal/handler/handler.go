// Package handler 是 M1 独立网关的 HTTP 层（标准库 net/http，
// 不依赖 sub2api 的 Gin 栈，保持网关可独立运行与测试）。
//
// 对外协议（兼容 Runway Dev API 格式）：
//
//	POST /v1/text_to_video   {model, prompt_text, duration, ratio}
//	POST /v1/image_to_video  {model, prompt_text, image, duration, ratio}
//	GET  /v1/tasks/:id
//	DELETE /v1/tasks/:id
//	GET  /v1/credits         （余额查询）
//	GET  /health
//
// 鉴权：下游调用方带 Authorization: Bearer <网关自发 Key>；
// 上游 Runway 登录态（AccessToken）只存在服务端内存/加密配置，
// 永不回显、永不进日志。
package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"runway-gateway/internal/adapter"
	"runway-gateway/internal/store"
)

// Server 是网关 HTTP 服务。
type Server struct {
	Adapter adapter.Adapter
	Session adapter.Session
	Store   *store.Store
	// APIKey 是网关自发 key（下游鉴权用）；空表示不鉴权（仅本地测试）。
	APIKey string
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/health":
		s.writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "adapter": "unverified"})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/text_to_video":
		s.create(w, r, false)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/image_to_video":
		s.create(w, r, true)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/tasks/"):
		s.getTask(w, r)
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/tasks/"):
		s.deleteTask(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/v1/credits":
		s.credits(w, r)
	default:
		s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "not_found"})
	}
}

func (s *Server) authOK(r *http.Request) bool {
	if s.APIKey == "" {
		return true
	}
	return strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")) == s.APIKey
}

func (s *Server) ownerKey(r *http.Request) string {
	// 只存下游 Key 的哈希，不存原值。
	sum := sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
	return hex.EncodeToString(sum[:8])
}

func (s *Server) create(w http.ResponseWriter, r *http.Request, image bool) {
	if !s.authOK(r) {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "read_body_failed"})
		return
	}
	req, err := parseCreate(body, image)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	task, err := s.Adapter.CreateTask(r.Context(), s.Session, req)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"error": "runway_upstream_unavailable", "detail": "runway upstream error; see server log"})
		return
	}
	b := s.Store.Create(s.ownerKey(r), task.ID, req.Model, req.DurationSeconds, req.Resolution)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"id": b.TaskKey, "status": task.Status, "model": req.Model, "duration": req.DurationSeconds, "resolution": req.Resolution,
	})
}

func (s *Server) getTask(w http.ResponseWriter, r *http.Request) {
	if !s.authOK(r) {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v1/tasks/")
	taskKey := "runway:" + strings.TrimSpace(id)
	b := s.Store.Get(taskKey, s.ownerKey(r))
	if b == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "task_not_found"})
		return
	}
	task, err := s.Adapter.GetTask(r.Context(), s.Session, id)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"error": "runway_upstream_unavailable"})
		return
	}
	credits := 0
	if task.Status == "succeeded" && task.VideoURL != "" {
		if c, first, err := s.Store.ClaimBilling(taskKey, s.ownerKey(r)); err == nil && first {
			credits = c
		}
	}
	out := map[string]any{"id": task.ID, "status": task.Status, "model": task.Model, "duration": task.DurationSeconds}
	if task.VideoURL != "" {
		out["video_url"] = task.VideoURL
		out["output"] = []string{task.VideoURL}
	}
	if task.FailureReason != "" {
		out["failure_reason"] = task.FailureReason
	}
	if credits > 0 {
		out["credits_charged"] = credits
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteTask(w http.ResponseWriter, r *http.Request) {
	if !s.authOK(r) {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v1/tasks/")
	taskKey := "runway:" + strings.TrimSpace(id)
	if s.Store.Get(taskKey, s.ownerKey(r)) == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "task_not_found"})
		return
	}
	if err := s.Adapter.DeleteTask(r.Context(), s.Session, id); err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"error": "runway_upstream_unavailable"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": "cancelled"})
}

func (s *Server) credits(w http.ResponseWriter, r *http.Request) {
	if !s.authOK(r) {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	credits, err := s.Adapter.GetCredits(r.Context(), s.Session)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"error": "runway_upstream_unavailable"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"credits": credits})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, payload map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func parseCreate(body []byte, image bool) (adapter.CreateRequest, error) {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return adapter.CreateRequest{}, err
	}
	model, _ := raw["model"].(string)
	prompt, _ := raw["prompt_text"].(string)
	if prompt == "" {
		prompt, _ = raw["prompt"].(string)
	}
	if strings.TrimSpace(model) == "" {
		return adapter.CreateRequest{}, errBad("model is required")
	}
	if strings.TrimSpace(prompt) == "" {
		return adapter.CreateRequest{}, errBad("prompt_text is required")
	}
	if adapter.CreditsPerSecond(model) < 0 {
		return adapter.CreateRequest{}, errBad("unsupported runway model: " + model)
	}
	duration := 5
	if v, ok := raw["duration"].(float64); ok && v != 0 {
		duration = int(v)
	}
	if duration < 2 || duration > 10 {
		return adapter.CreateRequest{}, errBad("duration must be between 2 and 10 seconds")
	}
	ratio, _ := raw["ratio"].(string)
	if ratio == "" {
		ratio = "16:9"
	}
	resolution, _ := raw["resolution"].(string)
	if resolution == "" {
		resolution = "720p"
	}
	if resolution != "720p" && resolution != "1080p" {
		return adapter.CreateRequest{}, errBad("unsupported resolution: " + resolution)
	}
	if adapter.CreditsForResolution(model, duration, resolution) < 0 {
		return adapter.CreateRequest{}, errBad("cannot price model " + model)
	}
	req := adapter.CreateRequest{Model: model, Prompt: prompt, DurationSeconds: duration, Ratio: ratio, Resolution: resolution}
	if image {
		img, _ := raw["image"].(string)
		if strings.HasPrefix(img, "data:") {
			req.ImageDataURL = img
		} else {
			req.ImageURL = img
		}
	}
	return req, nil
}

type badError string

func errBad(msg string) error    { return badError(msg) }
func (e badError) Error() string { return string(e) }
