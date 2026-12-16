package handler

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Capture the native task response without committing its headers to Codex.
type seedanceTaskWriter struct {
	gin.ResponseWriter
	header  http.Header
	body    bytes.Buffer
	status  int
	written bool
}

func (w *seedanceTaskWriter) Header() http.Header { return w.header }
func (w *seedanceTaskWriter) Status() int         { return w.status }
func (w *seedanceTaskWriter) Written() bool       { return w.written }
func (w *seedanceTaskWriter) Size() int {
	if !w.written {
		return -1
	}
	return w.body.Len()
}
func (w *seedanceTaskWriter) WriteHeader(status int) {
	if !w.written {
		w.status = status
	}
}
func (w *seedanceTaskWriter) WriteHeaderNow() { w.written = true }
func (w *seedanceTaskWriter) Flush()          { w.WriteHeaderNow() }
func (w *seedanceTaskWriter) Write(p []byte) (int, error) {
	w.WriteHeaderNow()
	return w.body.Write(p)
}
func (w *seedanceTaskWriter) WriteString(s string) (int, error) {
	w.WriteHeaderNow()
	return w.body.WriteString(s)
}

func captureSeedanceTask(c *gin.Context, ctx context.Context, handler gin.HandlerFunc, method, path, id string, body []byte) *seedanceTaskWriter {
	writer := &seedanceTaskWriter{ResponseWriter: c.Writer, header: make(http.Header), status: http.StatusOK}
	request, params, originalWriter := c.Request, c.Params, c.Writer
	defer func() { c.Request, c.Params, c.Writer = request, params, originalWriter }()
	c.Request = request.Clone(ctx)
	c.Request.Method = method
	c.Request.URL.Path = path
	c.Request.URL.RawPath = ""
	c.Request.URL.RawQuery = ""
	if id != "" {
		c.Request.URL.Path += "/" + id
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	c.Request.ContentLength = int64(len(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "task_id", Value: id}}
	c.Writer = writer
	handler(c)
	return writer
}

var runwayBridgePollInterval = 5 * time.Second

func shouldDispatchRunwayVideo(c *gin.Context, apiKey *service.APIKey, reqModel string) bool {
	if apiKey == nil || apiKey.Group == nil {
		return false
	}
	if _, ok := service.LookupRunwayModelSpec(reqModel); !ok {
		return false
	}
	return effectiveAPIKeyPlatform(c, apiKey) == service.PlatformRunway
}

func shouldHandleVideoResponsesBridge(c *gin.Context, apiKey *service.APIKey, reqModel string) bool {
	if shouldDispatchRunwayVideo(c, apiKey, reqModel) {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(reqModel), "seedance-2-5")
}

func extractImageURLFromPart(part gjson.Result) string {
	switch part.Get("type").String() {
	case "input_image", "image_url", "image":
		if u := part.Get("image_url"); u.Exists() {
			if u.Type == gjson.String && strings.TrimSpace(u.String()) != "" {
				return strings.TrimSpace(u.String())
			}
			if nested := strings.TrimSpace(u.Get("url").String()); nested != "" {
				return nested
			}
		}
		if src := part.Get("source"); src.Exists() {
			switch strings.ToLower(strings.TrimSpace(src.Get("type").String())) {
			case "url":
				if u := strings.TrimSpace(src.Get("url").String()); u != "" {
					return u
				}
			case "base64":
				data := strings.TrimSpace(src.Get("data").String())
				mediaType := strings.TrimSpace(src.Get("media_type").String())
				if mediaType == "" {
					mediaType = "image/png"
				}
				if data != "" {
					return "data:" + mediaType + ";base64," + data
				}
			}
		}
		if u := strings.TrimSpace(part.Get("url").String()); u != "" {
			return u
		}
	}
	return ""
}

func extractResponsesPromptAndImages(input gjson.Result) (string, []string) {
	if input.Type == gjson.String {
		return strings.TrimSpace(input.String()), nil
	}
	items := input.Array()
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Get("role").String() != "user" {
			continue
		}
		content := items[i].Get("content")
		if content.Type == gjson.String {
			return strings.TrimSpace(content.String()), nil
		}
		var text []string
		var imageURLs []string
		for _, part := range content.Array() {
			partType := part.Get("type").String()
			if partType == "input_text" || partType == "text" {
				if t := part.Get("text").String(); t != "" {
					text = append(text, t)
				}
			} else if u := extractImageURLFromPart(part); u != "" {
				imageURLs = append(imageURLs, u)
			}
		}
		return strings.TrimSpace(strings.Join(text, "\n")), imageURLs
	}
	return "", nil
}

func extractChatPromptAndImages(messages gjson.Result) (string, []string) {
	items := messages.Array()
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Get("role").String() != "user" {
			continue
		}
		content := items[i].Get("content")
		if content.Type == gjson.String {
			return strings.TrimSpace(content.String()), nil
		}
		var text []string
		var imageURLs []string
		for _, part := range content.Array() {
			partType := part.Get("type").String()
			if partType == "text" || partType == "input_text" {
				if t := part.Get("text").String(); t != "" {
					text = append(text, t)
				}
			} else if u := extractImageURLFromPart(part); u != "" {
				imageURLs = append(imageURLs, u)
			}
		}
		return strings.TrimSpace(strings.Join(text, "\n")), imageURLs
	}
	return "", nil
}

func buildRunwayBridgeRequest(body []byte, model, prompt string, imageURLs []string) (string, gin.H) {
	req := gin.H{
		"model":       model,
		"prompt_text": prompt,
	}
	createPath := EndpointRunwayTextToVideo

	// 1. Forward explicit reference_images / first_frame / end_frame top-level fields if present.
	hasExplicitRefs := false
	for _, field := range []string{"reference_images", "referenceImages", "references", "images"} {
		if v := gjson.GetBytes(body, field); v.Exists() && v.IsArray() && len(v.Array()) > 0 {
			req["reference_images"] = json.RawMessage(v.Raw)
			hasExplicitRefs = true
			createPath = EndpointRunwayImageToVideo
			break
		}
	}
	var firstFrame string
	for _, field := range []string{"prompt_image", "image_url", "image", "input_reference", "first_frame_image", "first_frame", "start_frame", "startFrame"} {
		if v := gjson.GetBytes(body, field); v.Exists() && v.Type != gjson.Null {
			if v.Type == gjson.String && strings.TrimSpace(v.String()) != "" {
				firstFrame = strings.TrimSpace(v.String())
				req["prompt_image"] = firstFrame
				createPath = EndpointRunwayImageToVideo
				break
			}
			if v.IsObject() {
				req["prompt_image"] = json.RawMessage(v.Raw)
				firstFrame = v.Raw
				createPath = EndpointRunwayImageToVideo
				break
			}
		}
	}
	for _, field := range []string{"end_frame_image", "end_frame", "endFrameImage", "endFrame", "last_frame_image", "last_frame", "lastFrame"} {
		if v := gjson.GetBytes(body, field); v.Exists() && v.Type != gjson.Null {
			if v.Type == gjson.String && strings.TrimSpace(v.String()) != "" {
				req["end_frame_image"] = strings.TrimSpace(v.String())
				createPath = EndpointRunwayImageToVideo
				break
			}
			if v.IsObject() {
				req["end_frame_image"] = json.RawMessage(v.Raw)
				createPath = EndpointRunwayImageToVideo
				break
			}
		}
	}

	// 2. Otherwise bridge multimodal message image parts:
	//    - If the model supports first+end keyframes without multi-image references and exactly 2 images were attached,
	//      map image[0] -> prompt_image (first_frame) and image[1] -> end_frame_image.
	//    - If the model supports multi-image references and the prompt explicitly mentions @图片1/@Image 1 with 1 image,
	//      pass it as reference_images so Runway binds the @ reference cleanly.
	//    - Otherwise: 1 image -> first_frame (prompt_image); 2+ images -> ordered multi-image reference_images.
	if !hasExplicitRefs && firstFrame == "" && len(imageURLs) > 0 {
		spec, hasSpec := service.LookupRunwayModelSpec(model)
		switch {
		case len(imageURLs) == 2 && hasSpec && spec.MaxImageReferences == 0 && spec.SupportsEndFrame:
			req["prompt_image"] = imageURLs[0]
			req["end_frame_image"] = imageURLs[1]
		case len(imageURLs) == 1 && hasSpec && spec.MaxImageReferences > 0 && promptReferencesImageTag(prompt):
			req["reference_images"] = imageURLs
		case len(imageURLs) == 1:
			req["prompt_image"] = imageURLs[0]
		default:
			req["reference_images"] = imageURLs
		}
		createPath = EndpointRunwayImageToVideo
	}
	for _, field := range []string{"duration", "duration_seconds", "seconds"} {
		if v := gjson.GetBytes(body, field); v.Exists() {
			if v.Type == gjson.Number && v.Int() > 0 {
				req["duration"] = int(v.Int())
				break
			}
			if v.Type == gjson.String && strings.TrimSpace(v.String()) != "" {
				req["seconds"] = strings.TrimSpace(v.String())
				break
			}
		}
	}
	if v := gjson.GetBytes(body, "resolution"); v.Exists() && v.Type == gjson.String && strings.TrimSpace(v.String()) != "" {
		req["resolution"] = strings.TrimSpace(v.String())
	} else if v := gjson.GetBytes(body, "size"); v.Exists() && v.Type == gjson.String && strings.TrimSpace(v.String()) != "" {
		req["size"] = strings.TrimSpace(v.String())
	}
	for _, field := range []string{"ratio", "aspect_ratio"} {
		if v := gjson.GetBytes(body, field); v.Exists() && v.Type == gjson.String && strings.TrimSpace(v.String()) != "" {
			req["ratio"] = strings.TrimSpace(v.String())
			break
		}
	}
	for _, field := range []string{"generate_audio", "audio"} {
		if v := gjson.GetBytes(body, field); v.Exists() && (v.Type == gjson.True || v.Type == gjson.False) {
			req["generate_audio"] = v.Bool()
			break
		}
	}
	if v := gjson.GetBytes(body, "output_format"); v.Exists() && v.Type == gjson.String && strings.TrimSpace(v.String()) != "" {
		req["output_format"] = strings.TrimSpace(v.String())
	}
	if v := gjson.GetBytes(body, "fps"); v.Exists() && v.Type == gjson.Number && v.Int() > 0 {
		req["fps"] = int(v.Int())
	}
	if v := gjson.GetBytes(body, "seed"); v.Exists() && v.Type == gjson.Number {
		req["seed"] = v.Int()
	}
	if v := gjson.GetBytes(body, "hdr"); v.Exists() && (v.Type == gjson.True || v.Type == gjson.False) {
		req["hdr"] = v.Bool()
	}
	return createPath, req
}

func promptReferencesImageTag(prompt string) bool {
	lower := strings.ToLower(prompt)
	return strings.Contains(prompt, "@图片1") ||
		strings.Contains(prompt, "@图1") ||
		strings.Contains(lower, "@image 1") ||
		strings.Contains(lower, "@image1")
}

func seedanceResponsePrompt(input gjson.Result) string {
	prompt, _ := extractResponsesPromptAndImages(input)
	return prompt
}

func (h *OpenAIGatewayHandler) seedanceResponses(c *gin.Context, body []byte, streamStarted *bool) {
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil || key.Group == nil {
		h.errorResponse(c, http.StatusForbidden, "permission_error", "Video generation requires an OpenAI, composite, or Runway group")
		return
	}
	model := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	prompt, imageURLs := extractResponsesPromptAndImages(gjson.GetBytes(body, "input"))
	if prompt == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Video generation requires a user text prompt")
		return
	}

	taskHandler := gin.HandlerFunc(h.SeedanceTasks)
	createPath, statusPath := "/api/v3/contents/generations/tasks", "/api/v3/contents/generations/tasks"
	videoURLField := "content.video_url"
	errorCode := "seedance_task_error"
	providerLabel := "Seedance"
	request := gin.H{"model": model}

	useRunway := shouldDispatchRunwayVideo(c, key, model)
	if useRunway {
		taskHandler = h.RunwayTasks
		statusPath = EndpointRunwayTasks
		videoURLField = "video_url"
		errorCode = "runway_task_error"
		providerLabel = "Runway"
		createPath, request = buildRunwayBridgeRequest(body, model, prompt, imageURLs)
		setActualUpstreamEndpoint(c, createPath)
	} else {
		switch key.Group.Platform {
		case service.PlatformOpenAI, service.PlatformComposite:
			request["content"] = []gin.H{{"type": "text", "text": prompt}}
		default:
			h.errorResponse(c, http.StatusForbidden, "permission_error", "Seedance requires an OpenAI, composite, or Runway group")
			return
		}
	}

	payload, _ := json.Marshal(request)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Minute)
	defer cancel()
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		h.errorResponse(c, http.StatusInternalServerError, "api_error", "Could not allocate response ID")
		return
	}
	task := captureSeedanceTask(c, ctx, taskHandler, http.MethodPost, createPath, "", payload)
	if task.status < 200 || task.status >= 300 {
		h.errorResponse(c, task.status, errorCode, seedanceTaskMessage(task, providerLabel+" task creation failed"))
		return
	}
	id := gjson.GetBytes(task.body.Bytes(), "id").String()
	if id == "" {
		h.errorResponse(c, http.StatusBadGateway, errorCode, providerLabel+" did not return a task ID")
		return
	}
	if initStatus := gjson.GetBytes(task.body.Bytes(), "status").String(); isImmediateVideoCreateFailure(initStatus) {
		h.errorResponse(c, http.StatusBadGateway, errorCode, seedanceTaskMessage(task, providerLabel+" ended with status "+initStatus)+" (task "+id+")")
		return
	}
	c.Header("Cache-Control", "no-store")
	response := gin.H{
		"id": fmt.Sprintf("resp_%x", nonce), "object": "response", "created_at": time.Now().Unix(),
		"model": model, "status": "in_progress", "output": []any{}, "error": nil,
	}
	stream := gjson.GetBytes(body, "stream").Bool()
	sequence := 0
	emit := func(event string, data gin.H) {
		data["type"] = event
		data["sequence_number"] = sequence
		sequence++
		encoded, _ := json.Marshal(data)
		fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, encoded)
		c.Writer.Flush()
	}
	if stream {
		c.Header("Content-Type", "text/event-stream")
		c.Header("X-Accel-Buffering", "no")
		*streamStarted = true
		emit("response.created", gin.H{"response": response})
	}
	fail := func(status int, message string) {
		if !stream {
			h.errorResponse(c, status, errorCode, message)
			return
		}
		response["status"] = "failed"
		response["error"] = gin.H{"code": errorCode, "message": message}
		emit("response.failed", gin.H{"response": response})
	}
	ticker := time.NewTicker(runwayBridgePollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			fail(http.StatusGatewayTimeout, providerLabel+" polling stopped. Query the existing task: "+id)
			return
		case <-ticker.C:
			if stream {
				fmt.Fprintf(c.Writer, ": waiting for %s\n\n", providerLabel)
				c.Writer.Flush()
			}
		}
		task = captureSeedanceTask(c, ctx, taskHandler, http.MethodGet, statusPath, id, nil)
		if task.status < 200 || task.status >= 300 {
			fail(task.status, seedanceTaskMessage(task, providerLabel+" status query failed")+" (task "+id+")")
			return
		}
		result := gjson.ParseBytes(task.body.Bytes())
		switch result.Get("status").String() {
		case "queued", "running", "pending":
			continue
		case "succeeded":
			url := result.Get(videoURLField).String()
			if url == "" {
				fail(http.StatusBadGateway, providerLabel+" returned no video URL for task "+id)
				return
			}
			part := gin.H{"type": "output_text", "text": "Video: " + url + "\nTask ID: " + id, "annotations": []any{}}
			itemID := fmt.Sprintf("msg_%x", nonce)
			item := gin.H{"type": "message", "id": itemID, "role": "assistant", "status": "completed", "content": []gin.H{part}}
			response["status"] = "completed"
			response["output"] = []gin.H{item}
			if !stream {
				c.JSON(http.StatusOK, response)
				return
			}
			emit("response.output_item.added", gin.H{"output_index": 0, "item": gin.H{
				"type": "message", "id": itemID, "role": "assistant", "status": "in_progress", "content": []any{},
			}})
			emit("response.content_part.added", gin.H{"item_id": itemID, "output_index": 0, "content_index": 0,
				"part": gin.H{"type": "output_text", "text": "", "annotations": []any{}}})
			emit("response.output_text.delta", gin.H{"item_id": itemID, "output_index": 0, "content_index": 0, "delta": part["text"]})
			emit("response.output_text.done", gin.H{"item_id": itemID, "output_index": 0, "content_index": 0, "text": part["text"]})
			emit("response.content_part.done", gin.H{"item_id": itemID, "output_index": 0, "content_index": 0, "part": part})
			emit("response.output_item.done", gin.H{"output_index": 0, "item": item})
			emit("response.completed", gin.H{"response": response})
			return
		default:
			fail(http.StatusBadGateway, seedanceTaskMessage(task, providerLabel+" ended with status "+result.Get("status").String())+" (task "+id+")")
			return
		}
	}
}

// runwayChatCompletions bridges OpenAI Chat Completions requests for any Runway
// video model to RunwayTasks, polling until completion and returning either a
// standard chat.completion JSON payload or SSE chat.completion.chunk stream.
func (h *OpenAIGatewayHandler) runwayChatCompletions(c *gin.Context, body []byte, streamStarted *bool) {
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil || key.Group == nil {
		h.errorResponse(c, http.StatusForbidden, "permission_error", "Runway requires a Runway or composite group")
		return
	}
	model := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	prompt, imageURLs := extractChatPromptAndImages(gjson.GetBytes(body, "messages"))
	if prompt == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Runway video generation requires a user text prompt")
		return
	}
	createPath, request := buildRunwayBridgeRequest(body, model, prompt, imageURLs)
	setActualUpstreamEndpoint(c, createPath)
	payload, _ := json.Marshal(request)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Minute)
	defer cancel()
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		h.errorResponse(c, http.StatusInternalServerError, "api_error", "Could not allocate completion ID")
		return
	}

	task := captureSeedanceTask(c, ctx, h.RunwayTasks, http.MethodPost, createPath, "", payload)
	if task.status < 200 || task.status >= 300 {
		h.errorResponse(c, task.status, "runway_task_error", seedanceTaskMessage(task, "Runway task creation failed"))
		return
	}
	id := gjson.GetBytes(task.body.Bytes(), "id").String()
	if id == "" {
		h.errorResponse(c, http.StatusBadGateway, "runway_task_error", "Runway did not return a task ID")
		return
	}
	if initStatus := gjson.GetBytes(task.body.Bytes(), "status").String(); isImmediateVideoCreateFailure(initStatus) {
		h.errorResponse(c, http.StatusBadGateway, "runway_task_error", seedanceTaskMessage(task, "Runway ended with status "+initStatus)+" (task "+id+")")
		return
	}

	c.Header("Cache-Control", "no-store")
	completionID := fmt.Sprintf("chatcmpl-%x", nonce[:12])
	created := time.Now().Unix()
	stream := gjson.GetBytes(body, "stream").Bool()

	emitChunk := func(delta gin.H, finishReason any) {
		chunk := gin.H{
			"id":      completionID,
			"object":  "chat.completion.chunk",
			"created": created,
			"model":   model,
			"choices": []gin.H{{
				"index":         0,
				"delta":         delta,
				"finish_reason": finishReason,
			}},
		}
		encoded, _ := json.Marshal(chunk)
		fmt.Fprintf(c.Writer, "data: %s\n\n", encoded)
		c.Writer.Flush()
	}

	if stream {
		c.Header("Content-Type", "text/event-stream")
		c.Header("X-Accel-Buffering", "no")
		*streamStarted = true
		emitChunk(gin.H{"role": "assistant", "content": ""}, nil)
	}

	fail := func(status int, message string) {
		if !stream {
			h.errorResponse(c, status, "runway_task_error", message)
			return
		}
		errPayload, _ := json.Marshal(gin.H{"error": gin.H{"type": "runway_task_error", "message": message}})
		fmt.Fprintf(c.Writer, "data: %s\n\ndata: [DONE]\n\n", errPayload)
		c.Writer.Flush()
	}

	ticker := time.NewTicker(runwayBridgePollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			fail(http.StatusGatewayTimeout, "Runway polling stopped. Query the existing task: "+id)
			return
		case <-ticker.C:
			if stream {
				fmt.Fprint(c.Writer, ": waiting for Runway\n\n")
				c.Writer.Flush()
			}
		}
		task = captureSeedanceTask(c, ctx, h.RunwayTasks, http.MethodGet, EndpointRunwayTasks, id, nil)
		if task.status < 200 || task.status >= 300 {
			fail(task.status, seedanceTaskMessage(task, "Runway status query failed")+" (task "+id+")")
			return
		}
		result := gjson.ParseBytes(task.body.Bytes())
		switch result.Get("status").String() {
		case "queued", "running", "pending":
			continue
		case "succeeded":
			url := result.Get("video_url").String()
			if url == "" {
				fail(http.StatusBadGateway, "Runway returned no video URL for task "+id)
				return
			}
			content := "Video: " + url + "\nTask ID: " + id
			if !stream {
				c.JSON(http.StatusOK, gin.H{
					"id":      completionID,
					"object":  "chat.completion",
					"created": created,
					"model":   model,
					"choices": []gin.H{{
						"index": 0,
						"message": gin.H{
							"role":    "assistant",
							"content": content,
						},
						"finish_reason": "stop",
					}},
					"usage": gin.H{
						"prompt_tokens":     0,
						"completion_tokens": 0,
						"total_tokens":      0,
					},
				})
				return
			}
			emitChunk(gin.H{"content": content}, nil)
			emitChunk(gin.H{}, "stop")
			fmt.Fprint(c.Writer, "data: [DONE]\n\n")
			c.Writer.Flush()
			return
		default:
			fail(http.StatusBadGateway, seedanceTaskMessage(task, "Runway ended with status "+result.Get("status").String())+" (task "+id+")")
			return
		}
	}
}

// runwayMessages bridges Anthropic Messages API (/v1/messages) requests for any
// Runway video model to RunwayTasks, returning a standard Anthropic message JSON
// payload or Anthropic SSE stream.
func (h *OpenAIGatewayHandler) runwayMessages(c *gin.Context, body []byte, streamStarted *bool) {
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil || key.Group == nil {
		h.anthropicErrorResponse(c, http.StatusForbidden, "permission_error", "Runway requires a Runway or composite group")
		return
	}
	model := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	prompt, imageURLs := extractChatPromptAndImages(gjson.GetBytes(body, "messages"))
	if prompt == "" {
		h.anthropicErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Runway video generation requires a user text prompt")
		return
	}
	createPath, request := buildRunwayBridgeRequest(body, model, prompt, imageURLs)
	setActualUpstreamEndpoint(c, createPath)
	payload, _ := json.Marshal(request)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Minute)
	defer cancel()
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		h.anthropicErrorResponse(c, http.StatusInternalServerError, "api_error", "Could not allocate message ID")
		return
	}

	task := captureSeedanceTask(c, ctx, h.RunwayTasks, http.MethodPost, createPath, "", payload)
	if task.status < 200 || task.status >= 300 {
		h.anthropicErrorResponse(c, task.status, "runway_task_error", seedanceTaskMessage(task, "Runway task creation failed"))
		return
	}
	id := gjson.GetBytes(task.body.Bytes(), "id").String()
	if id == "" {
		h.anthropicErrorResponse(c, http.StatusBadGateway, "runway_task_error", "Runway did not return a task ID")
		return
	}
	if initStatus := gjson.GetBytes(task.body.Bytes(), "status").String(); isImmediateVideoCreateFailure(initStatus) {
		h.anthropicErrorResponse(c, http.StatusBadGateway, "runway_task_error", seedanceTaskMessage(task, "Runway ended with status "+initStatus)+" (task "+id+")")
		return
	}

	c.Header("Cache-Control", "no-store")
	msgID := fmt.Sprintf("msg_%x", nonce[:12])
	stream := gjson.GetBytes(body, "stream").Bool()

	emitSSE := func(event string, data any) {
		encoded, _ := json.Marshal(data)
		fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, encoded)
		c.Writer.Flush()
	}

	if stream {
		c.Header("Content-Type", "text/event-stream")
		c.Header("X-Accel-Buffering", "no")
		*streamStarted = true
		emitSSE("message_start", gin.H{
			"type": "message_start",
			"message": gin.H{
				"id":            msgID,
				"type":          "message",
				"role":          "assistant",
				"model":         model,
				"content":       []any{},
				"stop_reason":   nil,
				"stop_sequence": nil,
				"usage":         gin.H{"input_tokens": 0, "output_tokens": 0},
			},
		})
		emitSSE("content_block_start", gin.H{
			"type":          "content_block_start",
			"index":         0,
			"content_block": gin.H{"type": "text", "text": ""},
		})
	}

	fail := func(status int, message string) {
		if !stream {
			h.anthropicErrorResponse(c, status, "runway_task_error", message)
			return
		}
		emitSSE("error", gin.H{
			"type": "error",
			"error": gin.H{
				"type":    "runway_task_error",
				"message": message,
			},
		})
	}

	ticker := time.NewTicker(runwayBridgePollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			fail(http.StatusGatewayTimeout, "Runway polling stopped. Query the existing task: "+id)
			return
		case <-ticker.C:
			if stream {
				emitSSE("ping", gin.H{"type": "ping"})
			}
		}
		task = captureSeedanceTask(c, ctx, h.RunwayTasks, http.MethodGet, EndpointRunwayTasks, id, nil)
		if task.status < 200 || task.status >= 300 {
			fail(task.status, seedanceTaskMessage(task, "Runway status query failed")+" (task "+id+")")
			return
		}
		result := gjson.ParseBytes(task.body.Bytes())
		switch result.Get("status").String() {
		case "queued", "running", "pending":
			continue
		case "succeeded":
			videoURL := result.Get("video_url").String()
			if videoURL == "" {
				fail(http.StatusBadGateway, "Runway returned no video URL for task "+id)
				return
			}
			content := "Video: " + videoURL + "\nTask ID: " + id
			if !stream {
				c.JSON(http.StatusOK, gin.H{
					"id":            msgID,
					"type":          "message",
					"role":          "assistant",
					"model":         model,
					"content":       []gin.H{{"type": "text", "text": content}},
					"stop_reason":   "end_turn",
					"stop_sequence": nil,
					"usage":         gin.H{"input_tokens": 0, "output_tokens": 0},
				})
				return
			}
			emitSSE("content_block_delta", gin.H{
				"type":  "content_block_delta",
				"index": 0,
				"delta": gin.H{"type": "text_delta", "text": content},
			})
			emitSSE("content_block_stop", gin.H{"type": "content_block_stop", "index": 0})
			emitSSE("message_delta", gin.H{
				"type":  "message_delta",
				"delta": gin.H{"stop_reason": "end_turn", "stop_sequence": nil},
				"usage": gin.H{"output_tokens": 1},
			})
			emitSSE("message_stop", gin.H{"type": "message_stop"})
			return
		default:
			fail(http.StatusBadGateway, seedanceTaskMessage(task, "Runway ended with status "+result.Get("status").String())+" (task "+id+")")
			return
		}
	}
}

func isImmediateVideoCreateFailure(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed", "cancelled", "canceled", "submission_unknown":
		return true
	default:
		return false
	}
}

func seedanceTaskMessage(task *seedanceTaskWriter, fallback string) string {
	result := gjson.ParseBytes(task.body.Bytes())
	for _, field := range []string{"error.message", "message"} {
		if message := result.Get(field).String(); message != "" {
			return message
		}
	}
	if reason := result.Get("failure_reason").String(); reason != "" {
		if reason == "upstream_rejected" || reason == "upstream_submission_uncertain" || reason == "upstream_insufficient_credits" {
			if stage := result.Get("submission_error.stage").String(); stage != "" {
				code := strings.TrimSpace(result.Get("submission_error.code").String())
				if status := result.Get("submission_error.http_status").Int(); status > 0 {
					if code != "" {
						return fmt.Sprintf("%s (%s, HTTP %d, %s)", reason, stage, status, code)
					}
					return fmt.Sprintf("%s (%s, HTTP %d)", reason, stage, status)
				}
				if code != "" {
					return fmt.Sprintf("%s (%s, %s)", reason, stage, code)
				}
				return fmt.Sprintf("%s (%s, no HTTP status)", reason, stage)
			}
		}
		return reason
	}
	return fallback
}
