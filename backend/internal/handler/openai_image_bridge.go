package handler

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const (
	endpointOpenAIImagesGenerations = "/v1/images/generations"
	endpointOpenAIImagesEdits       = "/v1/images/edits"
)

var openAIImageBridgeKeepaliveInterval = 3 * time.Second

// OpenAISignedImageMedia serves a locally cached generated image via a time-limited
// HMAC-signed URL so chat UIs (Magpie, CCSwitch, CherryStudio) and CLI agents (Codex,
// Claude Code) can preview or download images instantly without embedding megabytes of
// base64 in conversation context.
func (h *OpenAIGatewayHandler) OpenAISignedImageMedia(c *gin.Context) {
	if h.gatewayService == nil {
		h.errorResponse(c, http.StatusServiceUnavailable, "api_error", "Image media service is unavailable")
		return
	}
	mediaID := strings.TrimSpace(c.Param("media_id"))
	exp := strings.TrimSpace(c.Query("exp"))
	sig := strings.TrimSpace(c.Query("sig"))
	if !h.gatewayService.VerifyOpenAIImageMediaSignature(mediaID, exp, sig) {
		h.errorResponse(c, http.StatusForbidden, "invalid_signature", "Image link is invalid or has expired")
		return
	}
	filePath, contentType, err := h.gatewayService.LookupOpenAIImageMedia(mediaID)
	if err != nil {
		h.errorResponse(c, http.StatusNotFound, "not_found_error", "Generated image not found or expired")
		return
	}
	f, err := os.Open(filePath)
	if err != nil {
		h.errorResponse(c, http.StatusNotFound, "not_found_error", "Generated image not found or expired")
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || stat.IsDir() {
		h.errorResponse(c, http.StatusNotFound, "not_found_error", "Generated image not found or expired")
		return
	}
	disposition := "inline"
	if dl := strings.TrimSpace(c.Query("download")); dl == "1" || strings.EqualFold(dl, "true") {
		disposition = "attachment"
	}
	c.Header("Content-Type", contentType)
	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename="generated-%s"`, disposition, mediaID))
	c.Header("Cache-Control", "private, max-age=3600")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, mediaID, stat.ModTime(), f)
}

func (h *OpenAIGatewayHandler) resolveOpenAIImageBridgeModel(c *gin.Context, apiKey *service.APIKey, reqModel string) (string, bool) {
	if h == nil || h.gatewayService == nil || apiKey == nil || apiKey.Group == nil {
		return "", false
	}
	if effectiveAPIKeyPlatform(c, apiKey) != service.PlatformOpenAI {
		return "", false
	}
	return h.gatewayService.ResolveOpenAIImageBridgeTarget(c.Request.Context(), apiKey.Group, reqModel)
}

func buildOpenAIImageBridgeRequest(body []byte, targetModel, prompt string, imageURLs []string) (string, gin.H) {
	req := gin.H{
		"model":  targetModel,
		"prompt": prompt,
	}
	path := endpointOpenAIImagesGenerations
	if len(imageURLs) > 0 {
		path = endpointOpenAIImagesEdits
		imgs := make([]gin.H, 0, len(imageURLs))
		for _, u := range imageURLs {
			imgs = append(imgs, gin.H{"image_url": u})
		}
		req["images"] = imgs
	}
	for _, field := range []string{"size", "quality", "output_format", "background", "moderation", "style", "input_fidelity", "complexity"} {
		if v := gjson.GetBytes(body, field); v.Exists() && v.Type == gjson.String && strings.TrimSpace(v.String()) != "" {
			req[field] = strings.TrimSpace(v.String())
		}
	}
	if v := gjson.GetBytes(body, "n"); v.Exists() && v.Type == gjson.Number && v.Int() > 0 {
		req["n"] = int(v.Int())
	}
	if v := gjson.GetBytes(body, "output_compression"); v.Exists() && v.Type == gjson.Number {
		req["output_compression"] = int(v.Int())
	}
	return path, req
}

func cloneGinContextForImageBridge(c *gin.Context, ctx context.Context, path string, payload []byte, turnID string) (*gin.Context, *seedanceTaskWriter) {
	writer := &seedanceTaskWriter{
		ResponseWriter: c.Writer,
		header:         make(http.Header),
		status:         http.StatusOK,
	}
	child := c.Copy()
	if c.Keys != nil {
		keysCopy := make(map[string]any, len(c.Keys))
		for k, v := range c.Keys {
			keysCopy[k] = v
		}
		child.Keys = keysCopy
	}
	req := c.Request.Clone(ctx)
	req.Method = http.MethodPost
	req.URL.Path = path
	req.URL.RawPath = ""
	req.URL.RawQuery = ""
	req.Body = io.NopCloser(bytes.NewReader(payload))
	req.ContentLength = int64(len(payload))
	req.Header.Set("Content-Type", "application/json")
	// Suppress JSON whitespace keepalive inside h.Images so HTTP error status codes and
	// JSON payloads stay exact inside our internal capture writer.
	req.Header.Set("X-Codex-Image-Turn-Id", turnID)
	child.Request = req
	child.Writer = writer
	return child, writer
}

func (h *OpenAIGatewayHandler) invokeOpenAIImageBridge(
	c *gin.Context,
	ctx context.Context,
	path string,
	payload []byte,
	turnID string,
	keepaliveFn func(),
) *seedanceTaskWriter {
	child, writer := cloneGinContextForImageBridge(c, ctx, path, payload, turnID)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Images(child)
	}()

	if keepaliveFn == nil || openAIImageBridgeKeepaliveInterval <= 0 {
		<-done
		return writer
	}
	ticker := time.NewTicker(openAIImageBridgeKeepaliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return writer
		case <-ticker.C:
			keepaliveFn()
		}
	}
}

func formatOpenAIImageBridgeMarkdown(c *gin.Context, svc *service.OpenAIGatewayService, rawBody []byte) (string, error) {
	trimmed := bytes.TrimSpace(rawBody)
	if !gjson.ValidBytes(trimmed) {
		return "", fmt.Errorf("image generation returned an invalid response")
	}
	dataArr := gjson.GetBytes(trimmed, "data").Array()
	if len(dataArr) == 0 {
		return "", fmt.Errorf("image generation returned no images")
	}
	outputFmt := strings.TrimSpace(gjson.GetBytes(trimmed, "output_format").String())
	baseURL := buildRunwayExternalBaseURL(c)

	var parts []string
	for i, item := range dataArr {
		label := "Generated Image"
		if len(dataArr) > 1 {
			label = fmt.Sprintf("Generated Image %d", i+1)
		}
		imgURL := strings.TrimSpace(item.Get("url").String())
		downloadURL := ""
		if imgURL == "" {
			b64 := strings.TrimSpace(item.Get("b64_json").String())
			if b64 == "" {
				continue
			}
			rawImg, err := base64.StdEncoding.DecodeString(b64)
			if err != nil || len(rawImg) == 0 {
				continue
			}
			if svc != nil {
				if _, signed, storeErr := svc.StoreOpenAIImageMedia(rawImg, outputFmt, baseURL, service.OpenAIImageMediaDefaultSignTTL); storeErr == nil && signed != "" {
					imgURL = signed
					downloadURL = signed + "&download=1"
				}
			}
			if imgURL == "" {
				mimeType := "image/png"
				switch strings.ToLower(outputFmt) {
				case "jpeg", "jpg":
					mimeType = "image/jpeg"
				case "webp":
					mimeType = "image/webp"
				}
				imgURL = "data:" + mimeType + ";base64," + b64
			}
		}
		var b strings.Builder
		b.WriteString(fmt.Sprintf("![%s](%s)", label, imgURL))
		if downloadURL != "" {
			b.WriteString("\n\nDownload: ")
			b.WriteString(downloadURL)
		}
		if revised := strings.TrimSpace(item.Get("revised_prompt").String()); revised != "" {
			b.WriteString("\n\nRevised prompt: ")
			b.WriteString(revised)
		}
		parts = append(parts, b.String())
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("image generation response contained no decodable image data")
	}
	return strings.Join(parts, "\n\n"), nil
}

// openAIImageChatCompletions bridges POST /v1/chat/completions requests targeting a
// GPT image model (or explicit alias) to POST /v1/images/generations (or /edits).
func (h *OpenAIGatewayHandler) openAIImageChatCompletions(c *gin.Context, body []byte, reqModel, targetModel string, streamStarted *bool) {
	apiKey, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || apiKey == nil || apiKey.Group == nil {
		h.errorResponse(c, http.StatusForbidden, "permission_error", "Image generation requires an OpenAI or composite group")
		return
	}
	if !service.GroupAllowsImageGeneration(apiKey.Group) {
		h.errorResponse(c, http.StatusForbidden, "permission_error", service.ImageGenerationPermissionMessage())
		return
	}
	prompt, imageURLs := extractChatPromptAndImages(gjson.GetBytes(body, "messages"))
	if prompt == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Image generation requires a user text prompt")
		return
	}
	imagePath, imageReq := buildOpenAIImageBridgeRequest(body, targetModel, prompt, imageURLs)
	setActualUpstreamEndpoint(c, imagePath)
	payload, _ := json.Marshal(imageReq)

	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		h.errorResponse(c, http.StatusInternalServerError, "api_error", "Could not allocate completion ID")
		return
	}
	completionID := fmt.Sprintf("chatcmpl-%x", nonce)
	created := time.Now().Unix()
	stream := gjson.GetBytes(body, "stream").Bool()

	emitChunk := func(delta gin.H, finishReason any) {
		chunk := gin.H{
			"id":      completionID,
			"object":  "chat.completion.chunk",
			"created": created,
			"model":   reqModel,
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

	var keepaliveFn func()
	if stream {
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Type", "text/event-stream")
		c.Header("X-Accel-Buffering", "no")
		*streamStarted = true
		emitChunk(gin.H{"role": "assistant", "content": ""}, nil)
		keepaliveFn = func() {
			fmt.Fprint(c.Writer, ": generating image\n\n")
			c.Writer.Flush()
		}
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()
	res := h.invokeOpenAIImageBridge(c, ctx, imagePath, payload, "chat-"+completionID, keepaliveFn)
	if res.status < 200 || res.status >= 300 {
		msg := seedanceTaskMessage(res, "Image generation failed")
		if !stream {
			h.errorResponse(c, res.status, "image_generation_error", msg)
			return
		}
		errPayload, _ := json.Marshal(gin.H{"error": gin.H{"type": "image_generation_error", "message": msg}})
		fmt.Fprintf(c.Writer, "data: %s\n\ndata: [DONE]\n\n", errPayload)
		c.Writer.Flush()
		return
	}

	content, err := formatOpenAIImageBridgeMarkdown(c, h.gatewayService, res.body.Bytes())
	if err != nil {
		if !stream {
			h.errorResponse(c, http.StatusBadGateway, "image_generation_error", err.Error())
			return
		}
		errPayload, _ := json.Marshal(gin.H{"error": gin.H{"type": "image_generation_error", "message": err.Error()}})
		fmt.Fprintf(c.Writer, "data: %s\n\ndata: [DONE]\n\n", errPayload)
		c.Writer.Flush()
		return
	}

	if !stream {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{
			"id":      completionID,
			"object":  "chat.completion",
			"created": created,
			"model":   reqModel,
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
}

// openAIImageResponses bridges POST /v1/responses requests targeting a GPT image
// model (or explicit alias) to POST /v1/images/generations (or /edits).
func (h *OpenAIGatewayHandler) openAIImageResponses(c *gin.Context, body []byte, reqModel, targetModel string, streamStarted *bool) {
	apiKey, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || apiKey == nil || apiKey.Group == nil {
		h.errorResponse(c, http.StatusForbidden, "permission_error", "Image generation requires an OpenAI or composite group")
		return
	}
	if !service.GroupAllowsImageGeneration(apiKey.Group) {
		h.errorResponse(c, http.StatusForbidden, "permission_error", service.ImageGenerationPermissionMessage())
		return
	}
	prompt, imageURLs := extractResponsesPromptAndImages(gjson.GetBytes(body, "input"))
	if prompt == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Image generation requires a user text prompt")
		return
	}
	imagePath, imageReq := buildOpenAIImageBridgeRequest(body, targetModel, prompt, imageURLs)
	setActualUpstreamEndpoint(c, imagePath)
	payload, _ := json.Marshal(imageReq)

	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		h.errorResponse(c, http.StatusInternalServerError, "api_error", "Could not allocate response ID")
		return
	}
	respID := fmt.Sprintf("resp_%x", nonce)
	response := gin.H{
		"id": respID, "object": "response", "created_at": time.Now().Unix(),
		"model": reqModel, "status": "in_progress", "output": []any{}, "error": nil,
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

	var keepaliveFn func()
	if stream {
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Type", "text/event-stream")
		c.Header("X-Accel-Buffering", "no")
		*streamStarted = true
		emit("response.created", gin.H{"response": response})
		keepaliveFn = func() {
			fmt.Fprint(c.Writer, ": generating image\n\n")
			c.Writer.Flush()
		}
	}

	fail := func(status int, message string) {
		if !stream {
			h.errorResponse(c, status, "image_generation_error", message)
			return
		}
		response["status"] = "failed"
		response["error"] = gin.H{"code": "image_generation_error", "message": message}
		emit("response.failed", gin.H{"response": response})
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()
	res := h.invokeOpenAIImageBridge(c, ctx, imagePath, payload, "resp-"+respID, keepaliveFn)
	if res.status < 200 || res.status >= 300 {
		fail(res.status, seedanceTaskMessage(res, "Image generation failed"))
		return
	}

	content, err := formatOpenAIImageBridgeMarkdown(c, h.gatewayService, res.body.Bytes())
	if err != nil {
		fail(http.StatusBadGateway, err.Error())
		return
	}

	part := gin.H{"type": "output_text", "text": content, "annotations": []any{}}
	itemID := fmt.Sprintf("msg_%x", nonce)
	item := gin.H{"type": "message", "id": itemID, "role": "assistant", "status": "completed", "content": []gin.H{part}}
	response["status"] = "completed"
	response["output"] = []gin.H{item}
	if !stream {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, response)
		return
	}
	emit("response.output_item.added", gin.H{"output_index": 0, "item": gin.H{
		"type": "message", "id": itemID, "role": "assistant", "status": "in_progress", "content": []any{},
	}})
	emit("response.content_part.added", gin.H{"item_id": itemID, "output_index": 0, "content_index": 0,
		"part": gin.H{"type": "output_text", "text": "", "annotations": []any{}}})
	emit("response.output_text.delta", gin.H{"item_id": itemID, "output_index": 0, "content_index": 0, "delta": content})
	emit("response.output_text.done", gin.H{"item_id": itemID, "output_index": 0, "content_index": 0, "text": content})
	emit("response.content_part.done", gin.H{"item_id": itemID, "output_index": 0, "content_index": 0, "part": part})
	emit("response.output_item.done", gin.H{"output_index": 0, "item": item})
	emit("response.completed", gin.H{"response": response})
}

// openAIImageMessages bridges POST /v1/messages (Anthropic Messages API, e.g. CCSwitch /
// Claude Code) targeting a GPT image model (or explicit alias) to POST /v1/images/generations.
func (h *OpenAIGatewayHandler) openAIImageMessages(c *gin.Context, body []byte, reqModel, targetModel string, streamStarted *bool) {
	apiKey, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || apiKey == nil || apiKey.Group == nil {
		h.anthropicErrorResponse(c, http.StatusForbidden, "permission_error", "Image generation requires an OpenAI or composite group")
		return
	}
	if !service.GroupAllowsImageGeneration(apiKey.Group) {
		h.anthropicErrorResponse(c, http.StatusForbidden, "permission_error", service.ImageGenerationPermissionMessage())
		return
	}
	prompt, imageURLs := extractChatPromptAndImages(gjson.GetBytes(body, "messages"))
	if prompt == "" {
		h.anthropicErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Image generation requires a user text prompt")
		return
	}
	imagePath, imageReq := buildOpenAIImageBridgeRequest(body, targetModel, prompt, imageURLs)
	setActualUpstreamEndpoint(c, imagePath)
	payload, _ := json.Marshal(imageReq)

	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		h.anthropicErrorResponse(c, http.StatusInternalServerError, "api_error", "Could not allocate message ID")
		return
	}
	msgID := fmt.Sprintf("msg_%x", nonce)
	stream := gjson.GetBytes(body, "stream").Bool()

	emitSSE := func(event string, data any) {
		encoded, _ := json.Marshal(data)
		fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, encoded)
		c.Writer.Flush()
	}

	var keepaliveFn func()
	if stream {
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Type", "text/event-stream")
		c.Header("X-Accel-Buffering", "no")
		*streamStarted = true
		emitSSE("message_start", gin.H{
			"type": "message_start",
			"message": gin.H{
				"id":            msgID,
				"type":          "message",
				"role":          "assistant",
				"model":         reqModel,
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
		keepaliveFn = func() {
			emitSSE("ping", gin.H{"type": "ping"})
		}
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()
	res := h.invokeOpenAIImageBridge(c, ctx, imagePath, payload, "msg-"+msgID, keepaliveFn)
	if res.status < 200 || res.status >= 300 {
		msg := seedanceTaskMessage(res, "Image generation failed")
		if !stream {
			h.anthropicErrorResponse(c, res.status, "image_generation_error", msg)
			return
		}
		emitSSE("error", gin.H{"type": "error", "error": gin.H{"type": "image_generation_error", "message": msg}})
		return
	}

	content, err := formatOpenAIImageBridgeMarkdown(c, h.gatewayService, res.body.Bytes())
	if err != nil {
		if !stream {
			h.anthropicErrorResponse(c, http.StatusBadGateway, "image_generation_error", err.Error())
			return
		}
		emitSSE("error", gin.H{"type": "error", "error": gin.H{"type": "image_generation_error", "message": err.Error()}})
		return
	}

	if !stream {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{
			"id":            msgID,
			"type":          "message",
			"role":          "assistant",
			"model":         reqModel,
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
		"usage": gin.H{"output_tokens": 0},
	})
	emitSSE("message_stop", gin.H{"type": "message_stop"})
}
