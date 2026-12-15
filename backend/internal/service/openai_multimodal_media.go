package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
)

const (
	multimodalAudioMaxBytes       = 25 << 20 // 25 MiB
	multimodalVideoMaxBytes       = 50 << 20 // 50 MiB
	multimodalMediaFetchTimeout   = 20 * time.Second
	multimodalDefaultVideoFrames  = 6
	multimodalMaxVideoFrames      = 12
	multimodalFFmpegTimeout       = 25 * time.Second
	multimodalMaxExtractedFramePX = 1024
	multimodalMaxGIFPixels        = 16_000_000 // 16 MP cap to prevent GIF decompression OOM bombs
	multimodalMaxGIFFrames        = 2000
)

// MultimodalMediaError represents a client-facing validation or processing error
// (HTTP 400) encountered while normalizing audio/video inputs.
type MultimodalMediaError struct {
	Message string
}

func (e *MultimodalMediaError) Error() string {
	return e.Message
}

// bodyMayContainAudioOrVideo performs a zero-allocation fast-path scan so plain
// text / image requests incur zero JSON unmarshaling overhead.
func bodyMayContainAudioOrVideo(body []byte) bool {
	return bytes.Contains(body, []byte("input_audio")) ||
		bytes.Contains(body, []byte("audio_url")) ||
		bytes.Contains(body, []byte("video_url")) ||
		bytes.Contains(body, []byte("input_video"))
}

// NormalizeOpenAIMultimodalMediaRequest normalizes audio inputs (MP3/WAV/OGG/FLAC/M4A/WEBM
// via base64 or public URL) and extracts chronological frames from video inputs
// (video_url / input_video via GIF decoder or ffmpeg) for both OpenAI Responses
// (/v1/responses) and Chat Completions (/v1/chat/completions) protocols.
func NormalizeOpenAIMultimodalMediaRequest(ctx context.Context, body []byte, targetProtocol string) ([]byte, bool, error) {
	if len(body) == 0 || !bodyMayContainAudioOrVideo(body) {
		return body, false, nil
	}
	var root map[string]any
	if err := json.Unmarshal(body, &root); err != nil || root == nil {
		return body, false, nil
	}

	modified := false
	if input, ok := root["input"].([]any); ok {
		newInput, changed, err := normalizeMultimodalItemSlice(ctx, input, targetProtocol)
		if err != nil {
			return nil, false, err
		}
		if changed {
			root["input"] = newInput
			modified = true
		}
	}
	if messages, ok := root["messages"].([]any); ok {
		newMessages, changed, err := normalizeMultimodalItemSlice(ctx, messages, targetProtocol)
		if err != nil {
			return nil, false, err
		}
		if changed {
			root["messages"] = newMessages
			modified = true
		}
	}
	if !modified {
		return body, false, nil
	}
	rebuilt, err := json.Marshal(root)
	if err != nil {
		return nil, false, fmt.Errorf("marshal normalized multimodal request: %w", err)
	}
	return rebuilt, true, nil
}

func normalizeMultimodalItemSlice(ctx context.Context, items []any, targetProtocol string) ([]any, bool, error) {
	out := make([]any, 0, len(items))
	modified := false
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok || item == nil {
			out = append(out, rawItem)
			continue
		}
		itemType := strings.ToLower(strings.TrimSpace(firstNonEmptyString(item["type"])))
		switch itemType {
		case "input_audio", "audio_url":
			converted, err := normalizeAudioPart(ctx, item, targetProtocol)
			if err != nil {
				return nil, false, err
			}
			out = append(out, converted)
			modified = true
			continue
		case "video_url", "input_video":
			frameParts, err := extractVideoFrameParts(ctx, item, targetProtocol)
			if err != nil {
				return nil, false, err
			}
			out = append(out, frameParts...)
			modified = true
			continue
		}

		// Recurse into message.content array if present.
		if contentSlice, ok := item["content"].([]any); ok {
			newContent, changed, err := normalizeMultimodalPartSlice(ctx, contentSlice, targetProtocol)
			if err != nil {
				return nil, false, err
			}
			if changed {
				item["content"] = newContent
				modified = true
			}
		} else if contentMap, ok := item["content"].(map[string]any); ok {
			single, changed, err := normalizeMultimodalPartSlice(ctx, []any{contentMap}, targetProtocol)
			if err != nil {
				return nil, false, err
			}
			if changed {
				item["content"] = single
				modified = true
			}
		}
		out = append(out, item)
	}
	return out, modified, nil
}

func normalizeMultimodalPartSlice(ctx context.Context, parts []any, targetProtocol string) ([]any, bool, error) {
	out := make([]any, 0, len(parts))
	modified := false
	for _, rawPart := range parts {
		part, ok := rawPart.(map[string]any)
		if !ok || part == nil {
			out = append(out, rawPart)
			continue
		}
		partType := strings.ToLower(strings.TrimSpace(firstNonEmptyString(part["type"])))
		switch partType {
		case "input_audio", "audio_url":
			converted, err := normalizeAudioPart(ctx, part, targetProtocol)
			if err != nil {
				return nil, false, err
			}
			out = append(out, converted)
			modified = true
		case "video_url", "input_video":
			frameParts, err := extractVideoFrameParts(ctx, part, targetProtocol)
			if err != nil {
				return nil, false, err
			}
			out = append(out, frameParts...)
			modified = true
		default:
			out = append(out, rawPart)
		}
	}
	return out, modified, nil
}

// ── Audio normalization ──────────────────────────────────────────────────────

func normalizeAudioPart(ctx context.Context, part map[string]any, targetProtocol string) (map[string]any, error) {
	rawURL, data, format := extractAudioFields(part)
	if rawURL == "" && data == "" {
		return nil, &MultimodalMediaError{Message: "input_audio requires non-empty audio_url or input_audio.data"}
	}

	// If caller supplied an HTTP(S) URL, fetch and inline as base64 data URI so
	// upstream models never fail fetching domestic or short-lived URLs.
	if rawURL != "" && (strings.HasPrefix(strings.ToLower(rawURL), "http://") || strings.HasPrefix(strings.ToLower(rawURL), "https://")) {
		fetchedBytes, contentType, err := fetchPublicMultimodalMedia(ctx, rawURL, multimodalAudioMaxBytes)
		if err != nil {
			return nil, &MultimodalMediaError{Message: "failed to fetch audio_url: " + err.Error()}
		}
		b64 := base64.StdEncoding.EncodeToString(fetchedBytes)
		mimeType := apicompat.AudioFormatToMIME(firstNonEmptyTrimmed(format, contentType, filepath.Ext(rawURL)), b64)
		rawURL = "data:" + mimeType + ";base64," + b64
		data = b64
		format = apicompat.AudioMIMEToFormat(mimeType)
	}

	canonicalDataURI := apicompat.NormalizeAudioDataURI(data, format, rawURL)
	if canonicalDataURI == "" {
		return nil, &MultimodalMediaError{Message: "input_audio payload could not be normalized"}
	}

	if targetProtocol == APIProtocolChatCompletions {
		b64, fmtName, ok := apicompat.ParseAudioDataURI(canonicalDataURI)
		if ok {
			return map[string]any{
				"type": "input_audio",
				"input_audio": map[string]any{
					"data":   b64,
					"format": fmtName,
				},
			}, nil
		}
		return map[string]any{
			"type":      "audio_url",
			"audio_url": map[string]any{"url": canonicalDataURI},
		}, nil
	}

	// Target: OpenAI Responses API -> {"type": "input_audio", "audio_url": "data:audio/mpeg;base64,..."}
	// Upstream Responses rejects nested input_audio:{data,format} and rejects string format:"mp3".
	return map[string]any{
		"type":      "input_audio",
		"audio_url": canonicalDataURI,
	}, nil
}

func extractAudioFields(part map[string]any) (rawURL, data, format string) {
	if s, ok := part["audio_url"].(string); ok {
		rawURL = strings.TrimSpace(s)
	} else if m, ok := part["audio_url"].(map[string]any); ok {
		rawURL = strings.TrimSpace(firstNonEmptyString(m["url"], m["audio_url"]))
		format = strings.TrimSpace(firstNonEmptyString(m["format"]))
	}
	if m, ok := part["input_audio"].(map[string]any); ok {
		if rawURL == "" {
			rawURL = strings.TrimSpace(firstNonEmptyString(m["audio_url"], m["url"]))
		}
		if data == "" {
			data = strings.TrimSpace(firstNonEmptyString(m["data"]))
		}
		if format == "" {
			format = strings.TrimSpace(firstNonEmptyString(m["format"]))
		}
	}
	if data == "" {
		data = strings.TrimSpace(firstNonEmptyString(part["data"]))
	}
	if format == "" {
		if s, ok := part["format"].(string); ok {
			format = strings.TrimSpace(s)
		} else if fm, ok := part["format"].(map[string]any); ok {
			format = strings.TrimSpace(firstNonEmptyString(fm["type"]))
		}
	}
	return rawURL, data, format
}

// ── Video frame extraction ───────────────────────────────────────────────────

func extractVideoFrameParts(ctx context.Context, part map[string]any, targetProtocol string) ([]any, error) {
	videoSrc, maxFrames, reqFPS := extractVideoFields(part)
	if videoSrc == "" {
		return nil, &MultimodalMediaError{Message: "video_url/input_video requires a non-empty url or base64 data URI"}
	}
	if maxFrames <= 0 {
		maxFrames = multimodalDefaultVideoFrames
	}
	if maxFrames > multimodalMaxVideoFrames {
		maxFrames = multimodalMaxVideoFrames
	}

	videoBytes, contentType, err := loadMultimodalMediaBytes(ctx, videoSrc, multimodalVideoMaxBytes)
	if err != nil {
		return nil, &MultimodalMediaError{Message: "failed to load video input: " + err.Error()}
	}

	frames, durationSec, err := extractVideoKeyframesJPEG(ctx, videoBytes, contentType, maxFrames, reqFPS)
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 {
		return nil, &MultimodalMediaError{Message: "no video frames could be extracted from the supplied video"}
	}

	hint := fmt.Sprintf("[Video frames extracted: %d chronological frames", len(frames))
	if durationSec > 0 {
		hint += fmt.Sprintf(" across %.1fs", durationSec)
	}
	hint += ". Analyze these sequential frames as a continuous video.]"

	out := make([]any, 0, len(frames)+1)
	if targetProtocol == APIProtocolChatCompletions {
		out = append(out, map[string]any{"type": "text", "text": hint})
		for _, jpg := range frames {
			out = append(out, map[string]any{
				"type":      "image_url",
				"image_url": map[string]any{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg)},
			})
		}
		return out, nil
	}

	out = append(out, map[string]any{"type": "input_text", "text": hint})
	for _, jpg := range frames {
		out = append(out, map[string]any{
			"type":      "input_image",
			"image_url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg),
		})
	}
	return out, nil
}

func extractVideoFields(part map[string]any) (src string, maxFrames int, fps float64) {
	extractFromMap := func(m map[string]any) {
		if src == "" {
			src = strings.TrimSpace(firstNonEmptyString(m["url"], m["video_url"], m["data"], m["file_data"]))
		}
		if maxFrames == 0 {
			if n := parseOptionalPositiveInt(m["max_frames"]); n > 0 {
				maxFrames = n
			}
		}
		if fps == 0 {
			if f := parseOptionalPositiveFloat(m["fps"]); f > 0 {
				fps = f
			}
		}
	}
	if s, ok := part["video_url"].(string); ok {
		src = strings.TrimSpace(s)
	} else if m, ok := part["video_url"].(map[string]any); ok {
		extractFromMap(m)
	}
	if s, ok := part["input_video"].(string); ok && src == "" {
		src = strings.TrimSpace(s)
	} else if m, ok := part["input_video"].(map[string]any); ok {
		extractFromMap(m)
	}
	extractFromMap(part)
	return src, maxFrames, fps
}

func parseOptionalPositiveInt(v any) int {
	switch n := v.(type) {
	case float64:
		if n > 0 {
			return int(n)
		}
	case int:
		if n > 0 {
			return n
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(n)); err == nil && parsed > 0 {
			return parsed
		}
	}
	return 0
}

func parseOptionalPositiveFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		if n > 0 {
			return n
		}
	case int:
		if n > 0 {
			return float64(n)
		}
	case string:
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil && parsed > 0 {
			return parsed
		}
	}
	return 0
}

func extractVideoKeyframesJPEG(ctx context.Context, videoBytes []byte, contentType string, maxFrames int, reqFPS float64) ([][]byte, float64, error) {
	// 1. Pure-Go GIF frame extraction (works even without ffmpeg installed).
	if isGIFVideoBytes(videoBytes, contentType) {
		return extractGIFFramesJPEG(videoBytes, maxFrames)
	}

	// 2. General MP4/WebM/MOV/MKV/AVI extraction via ffmpeg.
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, 0, &MultimodalMediaError{
			Message: "automatic video frame extraction requires ffmpeg on the gateway host (not found in PATH); install ffmpeg or send pre-extracted frames as image_url/input_image parts",
		}
	}

	tmpDir, err := os.MkdirTemp("", "sub2api-vidframes-*")
	if err != nil {
		return nil, 0, fmt.Errorf("create temp dir for video frame extraction: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	inExt := videoExtensionFromContentType(contentType)
	inPath := filepath.Join(tmpDir, "input"+inExt)
	if err := os.WriteFile(inPath, videoBytes, 0o600); err != nil {
		return nil, 0, fmt.Errorf("write temp video: %w", err)
	}

	execCtx, cancel := context.WithTimeout(ctx, multimodalFFmpegTimeout)
	defer cancel()

	durationSec := probeVideoDurationSeconds(execCtx, inPath)
	fps := reqFPS
	if math.IsNaN(fps) || math.IsInf(fps, 0) || fps <= 0 {
		if durationSec > 0.2 {
			fps = float64(maxFrames) / durationSec
			if fps > 2.0 {
				fps = 2.0
			}
			if fps < 0.05 {
				fps = 0.05
			}
		} else {
			fps = 1.0
		}
	} else {
		if fps > 4.0 {
			fps = 4.0
		}
		if fps < 0.05 {
			fps = 0.05
		}
	}

	outPattern := filepath.Join(tmpDir, "frame_%03d.jpg")
	vf := fmt.Sprintf("fps=%.4f,scale='min(%d,iw)':-2", fps, multimodalMaxExtractedFramePX)
	cmd := exec.CommandContext(
		execCtx,
		ffmpegPath,
		"-nostdin",
		"-hide_banner",
		"-loglevel", "error",
		"-protocol_whitelist", "file",
		"-y",
		"-i", inPath,
		"-vf", vf,
		"-frames:v", strconv.Itoa(maxFrames),
		"-q:v", "4",
		outPattern,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if runErr := cmd.Run(); runErr != nil {
		// Retry with a single-frame fallback for ultra-short or single-frame clips.
		fallbackCmd := exec.CommandContext(
			execCtx,
			ffmpegPath,
			"-nostdin",
			"-hide_banner",
			"-loglevel", "error",
			"-protocol_whitelist", "file",
			"-y",
			"-i", inPath,
			"-vf", fmt.Sprintf("scale='min(%d,iw)':-2", multimodalMaxExtractedFramePX),
			"-frames:v", "1",
			"-q:v", "4",
			filepath.Join(tmpDir, "frame_001.jpg"),
		)
		var fbStderr bytes.Buffer
		fallbackCmd.Stderr = &fbStderr
		if fbErr := fallbackCmd.Run(); fbErr != nil {
			errDetail := strings.TrimSpace(firstNonEmptyTrimmed(stderr.String(), fbStderr.String(), runErr.Error()))
			return nil, 0, &MultimodalMediaError{Message: "video frame extraction failed: " + errDetail}
		}
	}

	entries, err := filepath.Glob(filepath.Join(tmpDir, "frame_*.jpg"))
	if err != nil {
		return nil, 0, err
	}
	sort.Strings(entries)
	if len(entries) > maxFrames {
		entries = entries[:maxFrames]
	}
	frames := make([][]byte, 0, len(entries))
	for _, fp := range entries {
		b, rErr := os.ReadFile(fp)
		if rErr == nil && len(b) > 0 {
			frames = append(frames, b)
		}
	}
	return frames, durationSec, nil
}

func probeVideoDurationSeconds(ctx context.Context, path string) float64 {
	ffprobePath, err := exec.LookPath("ffprobe")
	if err != nil {
		return 0
	}
	cmd := exec.CommandContext(
		ctx,
		ffprobePath,
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	val, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
		return 0
	}
	return val
}

func isGIFVideoBytes(data []byte, contentType string) bool {
	if strings.Contains(strings.ToLower(contentType), "gif") {
		return true
	}
	return len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a")
}

func extractGIFFramesJPEG(data []byte, maxFrames int) ([][]byte, float64, error) {
	decoded, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, 0, &MultimodalMediaError{Message: "invalid GIF video input: " + err.Error()}
	}
	total := len(decoded.Image)
	if total == 0 {
		return nil, 0, &MultimodalMediaError{Message: "GIF contains no frames"}
	}
	if total > multimodalMaxGIFFrames {
		return nil, 0, &MultimodalMediaError{Message: fmt.Sprintf("GIF frame count exceeds %d limit", multimodalMaxGIFFrames)}
	}
	var totalDelayCentis int
	for _, d := range decoded.Delay {
		totalDelayCentis += d
	}
	durationSec := float64(totalDelayCentis) / 100.0

	indices := sampleFrameIndices(total, maxFrames)
	targetSet := make(map[int]bool, len(indices))
	for _, idx := range indices {
		targetSet[idx] = true
	}

	bounds := decoded.Image[0].Bounds()
	if decoded.Config.Width > 0 && decoded.Config.Height > 0 {
		bounds = image.Rect(0, 0, decoded.Config.Width, decoded.Config.Height)
	}
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 || int64(bounds.Dx())*int64(bounds.Dy()) > multimodalMaxGIFPixels {
		return nil, 0, &MultimodalMediaError{Message: "GIF dimensions exceed maximum safe pixel limit"}
	}
	canvas := image.NewRGBA(bounds)
	frames := make([][]byte, 0, len(indices))

	for i, frame := range decoded.Image {
		draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)
		if !targetSet[i] {
			continue
		}
		var buf bytes.Buffer
		if encErr := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 80}); encErr == nil {
			frames = append(frames, buf.Bytes())
		}
	}
	return frames, durationSec, nil
}

func sampleFrameIndices(total, maxFrames int) []int {
	if total <= maxFrames {
		out := make([]int, total)
		for i := range out {
			out[i] = i
		}
		return out
	}
	if maxFrames <= 1 {
		return []int{0}
	}
	out := make([]int, 0, maxFrames)
	for i := 0; i < maxFrames; i++ {
		idx := int(math.Round(float64(i) * float64(total-1) / float64(maxFrames-1)))
		if len(out) == 0 || out[len(out)-1] != idx {
			out = append(out, idx)
		}
	}
	return out
}

func videoExtensionFromContentType(ct string) string {
	lower := strings.ToLower(strings.TrimSpace(ct))
	switch {
	case strings.Contains(lower, "webm"):
		return ".webm"
	case strings.Contains(lower, "quicktime"), strings.Contains(lower, "mov"):
		return ".mov"
	case strings.Contains(lower, "matroska"), strings.Contains(lower, "mkv"):
		return ".mkv"
	case strings.Contains(lower, "avi"):
		return ".avi"
	default:
		return ".mp4"
	}
}

func loadMultimodalMediaBytes(ctx context.Context, src string, maxBytes int64) ([]byte, string, error) {
	trimmed := strings.TrimSpace(src)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "data:") {
		comma := strings.IndexByte(trimmed, ',')
		if comma <= 5 {
			return nil, "", fmt.Errorf("malformed data URI")
		}
		header := trimmed[5:comma]
		payload := strings.TrimSpace(trimmed[comma+1:])
		if int64(len(payload))*3/4 > maxBytes {
			return nil, "", fmt.Errorf("media data URI exceeds %d MiB limit", maxBytes>>20)
		}
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(payload)
			if err != nil {
				return nil, "", fmt.Errorf("invalid base64 media payload")
			}
		}
		if int64(len(decoded)) > maxBytes {
			return nil, "", fmt.Errorf("media exceeds %d MiB limit", maxBytes>>20)
		}
		mimeType := strings.Split(header, ";")[0]
		return decoded, mimeType, nil
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return fetchPublicMultimodalMedia(ctx, trimmed, maxBytes)
	}
	return nil, "", fmt.Errorf("media source must be an http(s) URL or data URI")
}

func fetchPublicMultimodalMedia(ctx context.Context, rawURL string, maxBytes int64) ([]byte, string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return nil, "", fmt.Errorf("invalid media URL")
	}
	host := parsed.Hostname()
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return nil, "", fmt.Errorf("private media host is not allowed")
	}

	dialer := &net.Dialer{Timeout: 8 * time.Second}
	transport := &http.Transport{
		DialContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
			h, p, splitErr := net.SplitHostPort(addr)
			if splitErr != nil {
				return nil, splitErr
			}
			ips, lookupErr := net.DefaultResolver.LookupIPAddr(dctx, h)
			if lookupErr != nil || len(ips) == 0 {
				return nil, fmt.Errorf("resolve media host failed")
			}
			for _, ipAddr := range ips {
				if isBlockedMultimodalIP(ipAddr.IP) {
					return nil, fmt.Errorf("private or loopback media IP is not allowed")
				}
			}
			return dialer.DialContext(dctx, network, net.JoinHostPort(ips[0].IP.String(), p))
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Timeout:   multimodalMediaFetchTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("unsupported redirect scheme")
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HTTP %d from media URL", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > maxBytes {
		return nil, "", fmt.Errorf("remote media exceeds %d MiB limit", maxBytes>>20)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

var cgnatMultimodalCIDR = func() *net.IPNet {
	_, cidr, _ := net.ParseCIDR("100.64.0.0/10")
	return cidr
}()

func isBlockedMultimodalIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
		if cgnatMultimodalCIDR != nil && cgnatMultimodalCIDR.Contains(ip) {
			return true
		}
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}
