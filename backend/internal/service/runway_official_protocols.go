package service

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

// RunwayOfficialProtocol identifies the inbound official video API dialect so
// requests and responses match each provider's native REST contract while sharing
// RunwayVideoService's durable admission, balance hold, polling, and settlement.
type RunwayOfficialProtocol string

const (
	RunwayProtocolNative       RunwayOfficialProtocol = "native"        // Runway (/v1/text_to_video, /v1/image_to_video, /v1/tasks/:id)
	RunwayProtocolOpenAIVideos RunwayOfficialProtocol = "openai_videos" // OpenAI / xAI (/v1/videos, /v1/videos/generations, /v1/videos/:id)
	RunwayProtocolDashScope    RunwayOfficialProtocol = "dashscope"     // Alibaba DashScope / HappyWan / Wan (/api/v1/services/aigc/video-generation/video-synthesis, /api/v1/videos/tasks, /api/v1/tasks/:id)
	RunwayProtocolArkSeedance  RunwayOfficialProtocol = "ark_seedance"  // Volcengine Ark / Doubao Seedance (/api/v3/contents/generations/tasks)
	RunwayProtocolKling        RunwayOfficialProtocol = "kling"         // Kling AI (/v1/videos/text2video, /image2video, /multi-image2video, /omni-video)
	RunwayProtocolMiniMax      RunwayOfficialProtocol = "minimax"       // MiniMax Hailuo (/v1/video_generation, /v1/query/video_generation, /v1/files/retrieve)
	RunwayProtocolGoogleVeo    RunwayOfficialProtocol = "google_veo"    // Google Veo (/v1beta/models/{model}:predictLongRunning, /v1beta/operations/:id)
	RunwayProtocolLTX          RunwayOfficialProtocol = "ltx"           // Lightricks LTX (/v1|v2/text-to-video, /v1|v2/image-to-video)
)

// OfficialVideoRequestOptions configures protocol-specific request normalization.
type OfficialVideoRequestOptions struct {
	Protocol       RunwayOfficialProtocol
	RouteModel     string // URL path model (e.g. Google Veo /v1beta/models/{model}:predictLongRunning)
	IsImageToVideo bool
	IsMultiImage   bool
}

// NormalizedOfficialVideoRequest holds the canonical JSON payload accepted by
// ParseRunwayRequest / RunwayVideoService.Create plus optional extracted headers.
type NormalizedOfficialVideoRequest struct {
	Body                 []byte
	Model                string
	FallbackIdempotency  string
	NormalizedFromNative bool
}

var (
	arkFlagTokenPattern = regexp.MustCompile(`(?i)(?:^|\s)--(resolution|rs|ratio|rt|duration|dur|seed|watermark|wm|camera_fixed|cf|generate_audio|audio|frames|fps)\s+([^\s]+)`)
	klingImageRefRegex  = regexp.MustCompile(`<<<\s*image[_\s-]*(\d+)\s*>>>`)
)

// NormalizeOfficialVideoRequest translates any supported official video vendor
// request body (DashScope/HappyWan, Volcengine Ark/Seedance, Kling, MiniMax,
// Google Veo, Lightricks LTX, OpenAI/xAI, or native Runway) into canonical
// Runway JSON that passes ParseRunwayRequest and RunwayVideoService.Create.
func NormalizeOfficialVideoRequest(body []byte, opts OfficialVideoRequestOptions) (NormalizedOfficialVideoRequest, error) {
	if !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("request body must be a JSON object")
	}

	switch opts.Protocol {
	case RunwayProtocolDashScope:
		return normalizeDashScopeVideoRequest(body)
	case RunwayProtocolArkSeedance:
		return normalizeArkSeedanceVideoRequest(body)
	case RunwayProtocolKling:
		return normalizeKlingVideoRequest(body, opts)
	case RunwayProtocolMiniMax:
		return normalizeMiniMaxVideoRequest(body)
	case RunwayProtocolGoogleVeo:
		return normalizeGoogleVeoVideoRequest(body, opts.RouteModel)
	case RunwayProtocolLTX:
		return normalizeLTXVideoRequest(body)
	default:
		// Native / OpenAI Videos also tolerate DashScope nested input/parameters
		// or Ark content[] arrays when callers reuse a vendor payload on /v1/videos.
		if gjson.GetBytes(body, "input").IsObject() || gjson.GetBytes(body, "parameters").IsObject() {
			if gjson.GetBytes(body, "prompt").String() == "" && gjson.GetBytes(body, "prompt_text").String() == "" {
				return normalizeDashScopeVideoRequest(body)
			}
		}
		if gjson.GetBytes(body, "content").IsArray() && gjson.GetBytes(body, "prompt").String() == "" && gjson.GetBytes(body, "prompt_text").String() == "" {
			return normalizeArkSeedanceVideoRequest(body)
		}
		if gjson.GetBytes(body, "instances").IsArray() && gjson.GetBytes(body, "prompt").String() == "" {
			return normalizeGoogleVeoVideoRequest(body, opts.RouteModel)
		}
		model := strings.TrimSpace(gjson.GetBytes(body, "model").String())
		return NormalizedOfficialVideoRequest{
			Body:                 body,
			Model:                model,
			NormalizedFromNative: true,
		}, nil
	}
}

// ── 1. Alibaba DashScope / HappyWan / Wan ────────────────────────────────────

func normalizeDashScopeVideoRequest(body []byte) (NormalizedOfficialVideoRequest, error) {
	out := make(map[string]any)
	model := firstNonEmptyTrimmed(
		gjson.GetBytes(body, "model").String(),
		gjson.GetBytes(body, "model_name").String(),
	)
	if model == "" {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("model is required")
	}
	spec, ok := LookupRunwayModelSpec(model)
	if !ok {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("unsupported video model: %s", model)
	}
	out["model"] = spec.ID

	prompt := firstNonEmptyTrimmed(
		gjson.GetBytes(body, "input.prompt").String(),
		gjson.GetBytes(body, "input.text").String(),
		gjson.GetBytes(body, "prompt").String(),
		gjson.GetBytes(body, "prompt_text").String(),
	)
	if prompt == "" {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("input.prompt is required")
	}
	out["prompt"] = prompt

	// Images: support input.media[] (HappyWan/Wan 3.0 style), input.img_url,
	// input.first_frame_url, input.last_frame_url, input.reference_urls/reference_images.
	var firstFrame, endFrame string
	var refs []map[string]any

	if media := gjson.GetBytes(body, "input.media"); media.Exists() && media.IsArray() {
		for _, item := range media.Array() {
			raw, ok := extractFlexibleOfficialImage(item)
			if !ok {
				continue
			}
			role := strings.ToLower(strings.TrimSpace(firstNonEmptyTrimmed(
				item.Get("type").String(),
				item.Get("role").String(),
			)))
			switch role {
			case "first_frame", "start_frame", "first_frame_image":
				if firstFrame == "" {
					firstFrame = raw
				}
			case "last_frame", "end_frame", "last_frame_image", "end_frame_image":
				if endFrame == "" {
					endFrame = raw
				}
			case "", "reference", "reference_image", "image", "image_url", "reference_frame":
				refs = append(refs, map[string]any{"url": raw, "type": "reference"})
			}
		}
	}

	if firstFrame == "" {
		firstFrame = firstNonEmptyImageFromPaths(body,
			"input.first_frame_url", "input.img_url", "input.image_url", "input.image",
			"first_frame_url", "img_url", "image_url", "image", "prompt_image",
		)
	}
	if endFrame == "" {
		endFrame = firstNonEmptyImageFromPaths(body,
			"input.last_frame_url", "input.end_frame_url", "input.tail_frame_url",
			"last_frame_url", "end_frame_url", "end_frame_image",
		)
	}
	for _, refPath := range []string{"input.reference_urls", "input.reference_images", "input.ref_images", "reference_images"} {
		if arr := gjson.GetBytes(body, refPath); arr.Exists() && arr.IsArray() {
			for _, item := range arr.Array() {
				if raw, ok := extractFlexibleOfficialImage(item); ok {
					refs = append(refs, map[string]any{"url": raw, "type": "reference"})
				}
			}
		}
	}
	// If only a single untyped reference image was provided on an I2V-only or standard model
	// with no explicit firstFrame and the model has no multi-ref support, promote it to firstFrame.
	if firstFrame == "" && len(refs) == 1 && spec.MaxImageReferences == 0 {
		firstFrame, _ = refs[0]["url"].(string)
		refs = nil
	}

	if firstFrame != "" {
		out["image_url"] = firstFrame
	}
	if endFrame != "" {
		out["end_frame_image"] = endFrame
	}
	if len(refs) > 0 {
		out["reference_images"] = refs
	}

	// Parameters (nested parameters.* first, fallback to top-level)
	res := firstNonEmptyTrimmed(
		gjson.GetBytes(body, "parameters.resolution").String(),
		gjson.GetBytes(body, "resolution").String(),
	)
	ratio := firstNonEmptyTrimmed(
		gjson.GetBytes(body, "parameters.ratio").String(),
		gjson.GetBytes(body, "parameters.aspect_ratio").String(),
		gjson.GetBytes(body, "ratio").String(),
		gjson.GetBytes(body, "aspect_ratio").String(),
	)
	size := firstNonEmptyTrimmed(
		gjson.GetBytes(body, "parameters.size").String(),
		gjson.GetBytes(body, "size").String(),
	)
	if size != "" {
		parsedRes, parsedRatio := parseRunwaySizeHint(size)
		if res == "" && parsedRes != "" {
			res = parsedRes
		}
		if ratio == "" && parsedRatio != "" {
			ratio = parsedRatio
		}
	}
	if res != "" {
		out["resolution"] = res
	}
	if ratio != "" {
		out["ratio"] = ratio
	}
	if dur, ok := firstDurationFromPaths(body, "parameters.duration", "parameters.duration_seconds", "duration", "duration_seconds"); ok {
		out["duration"] = dur
	}
	if audio, ok := firstBoolFromPaths(body, "parameters.audio", "parameters.generate_audio", "audio", "generate_audio"); ok && spec.SupportsAudio {
		out["generate_audio"] = audio
	}
	if seed, ok := firstInt64FromPaths(body, "parameters.seed", "seed"); ok && seed >= 0 && spec.SupportsSeed {
		out["seed"] = seed
	}
	if format := firstNonEmptyTrimmed(gjson.GetBytes(body, "parameters.output_format").String(), gjson.GetBytes(body, "output_format").String()); format != "" && spec.SupportsOutputFormat {
		out["output_format"] = strings.ToLower(format)
	}
	if fps, ok := firstInt64FromPaths(body, "parameters.fps", "fps"); ok && fps > 0 && spec.SupportsFPS {
		out["fps"] = int(fps)
	}
	if hdr, ok := firstBoolFromPaths(body, "parameters.hdr", "hdr"); ok && spec.SupportsHDR {
		out["hdr"] = hdr
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		return NormalizedOfficialVideoRequest{}, err
	}
	return NormalizedOfficialVideoRequest{Body: encoded, Model: spec.ID}, nil
}

// ── 2. Volcengine Ark / Doubao Seedance ──────────────────────────────────────

func normalizeArkSeedanceVideoRequest(body []byte) (NormalizedOfficialVideoRequest, error) {
	out := make(map[string]any)
	model := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	if model == "" {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("model is required")
	}
	spec, ok := LookupRunwayModelSpec(model)
	if !ok {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("unsupported video model: %s", model)
	}
	out["model"] = spec.ID

	var textParts []string
	var firstFrame, endFrame string
	var untypedImages []string
	var refs []map[string]any

	if content := gjson.GetBytes(body, "content"); content.Exists() && content.IsArray() {
		for _, item := range content.Array() {
			itemType := strings.ToLower(strings.TrimSpace(item.Get("type").String()))
			switch itemType {
			case "text":
				if txt := strings.TrimSpace(item.Get("text").String()); txt != "" {
					textParts = append(textParts, txt)
				}
			case "image_url", "image", "input_image":
				raw, ok := extractFlexibleOfficialImage(item)
				if !ok {
					continue
				}
				role := strings.ToLower(strings.TrimSpace(item.Get("role").String()))
				switch role {
				case "first_frame", "start_frame":
					if firstFrame == "" {
						firstFrame = raw
					}
				case "last_frame", "end_frame":
					if endFrame == "" {
						endFrame = raw
					}
				case "reference_image", "reference":
					refs = append(refs, map[string]any{"url": raw, "type": "reference"})
				default:
					untypedImages = append(untypedImages, raw)
				}
			}
		}
	}

	// Untyped images in Ark content[]:
	// - 1 image -> first_frame
	// - 2+ images -> if model supports references and no explicit first_frame, treat as reference_images (or first/last when refs not supported)
	if len(untypedImages) == 1 && firstFrame == "" {
		firstFrame = untypedImages[0]
	} else if len(untypedImages) > 1 {
		if spec.MaxImageReferences > 0 {
			for _, img := range untypedImages {
				refs = append(refs, map[string]any{"url": img, "type": "reference"})
			}
		} else {
			if firstFrame == "" {
				firstFrame = untypedImages[0]
			}
			if endFrame == "" && spec.SupportsEndFrame {
				endFrame = untypedImages[1]
			}
		}
	}

	rawPrompt := strings.TrimSpace(strings.Join(textParts, "\n"))
	if rawPrompt == "" {
		rawPrompt = firstNonEmptyTrimmed(gjson.GetBytes(body, "prompt").String(), gjson.GetBytes(body, "prompt_text").String())
	}
	cleanPrompt, inlineFlags := parseArkInlineFlags(rawPrompt)
	if cleanPrompt == "" {
		cleanPrompt = rawPrompt
	}
	if cleanPrompt == "" {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("content text prompt is required")
	}
	out["prompt"] = cleanPrompt

	if firstFrame != "" {
		out["image_url"] = firstFrame
	}
	if endFrame != "" {
		out["end_frame_image"] = endFrame
	}
	if len(refs) > 0 {
		out["reference_images"] = refs
	}

	res := firstNonEmptyTrimmed(gjson.GetBytes(body, "resolution").String(), inlineFlags.resolution)
	ratio := firstNonEmptyTrimmed(
		gjson.GetBytes(body, "ratio").String(),
		gjson.GetBytes(body, "aspect_ratio").String(),
		inlineFlags.ratio,
	)
	if res != "" {
		out["resolution"] = res
	}
	if ratio != "" {
		out["ratio"] = ratio
	}
	if dur, ok := firstDurationFromPaths(body, "duration", "duration_seconds"); ok && dur > 0 {
		out["duration"] = dur
	} else if inlineFlags.duration > 0 {
		out["duration"] = inlineFlags.duration
	} else if frames, ok := firstInt64FromPaths(body, "frames"); ok && frames > 0 {
		// Ark frames formula: 24 * seconds + 1
		sec := int((frames + 11) / 24)
		if sec >= spec.MinDuration && sec <= spec.MaxDuration {
			out["duration"] = sec
		}
	}
	if seed, ok := firstInt64FromPaths(body, "seed"); ok && seed >= 0 && spec.SupportsSeed {
		out["seed"] = seed
	} else if inlineFlags.seed != nil && *inlineFlags.seed >= 0 && spec.SupportsSeed {
		out["seed"] = *inlineFlags.seed
	}
	if audio, ok := firstBoolFromPaths(body, "generate_audio", "audio"); ok && spec.SupportsAudio {
		out["generate_audio"] = audio
	} else if inlineFlags.audio != nil && spec.SupportsAudio {
		out["generate_audio"] = *inlineFlags.audio
	}
	if format := strings.TrimSpace(gjson.GetBytes(body, "output_format").String()); format != "" && spec.SupportsOutputFormat {
		out["output_format"] = strings.ToLower(format)
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		return NormalizedOfficialVideoRequest{}, err
	}
	return NormalizedOfficialVideoRequest{Body: encoded, Model: spec.ID}, nil
}

type arkInlineFlags struct {
	resolution string
	ratio      string
	duration   int
	seed       *int64
	audio      *bool
}

func parseArkInlineFlags(prompt string) (string, arkInlineFlags) {
	var flags arkInlineFlags
	if !strings.Contains(prompt, "--") {
		return strings.TrimSpace(prompt), flags
	}
	matches := arkFlagTokenPattern.FindAllStringSubmatch(prompt, -1)
	for _, m := range matches {
		if len(m) < 3 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(m[1]))
		v := strings.TrimSpace(m[2])
		switch k {
		case "resolution", "rs":
			flags.resolution = v
		case "ratio", "rt":
			flags.ratio = v
		case "duration", "dur":
			if n, err := strconv.Atoi(strings.TrimSuffix(strings.ToLower(v), "s")); err == nil && n > 0 {
				flags.duration = n
			}
		case "seed":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				flags.seed = &n
			}
		case "generate_audio", "audio":
			if b, err := strconv.ParseBool(strings.ToLower(v)); err == nil {
				flags.audio = &b
			}
		}
	}
	cleaned := strings.TrimSpace(arkFlagTokenPattern.ReplaceAllString(prompt, ""))
	return cleaned, flags
}

// ── 3. Kling AI Official API ─────────────────────────────────────────────────

func normalizeKlingVideoRequest(body []byte, opts OfficialVideoRequestOptions) (NormalizedOfficialVideoRequest, error) {
	out := make(map[string]any)
	model := firstNonEmptyTrimmed(
		gjson.GetBytes(body, "model_name").String(),
		gjson.GetBytes(body, "model").String(),
	)
	if model == "" {
		// Kling official docs allow omitting model_name (defaults to latest Kling model).
		model = RunwayModelKling4
	}
	spec, ok := LookupRunwayModelSpec(model)
	if !ok {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("unsupported kling model: %s", model)
	}
	out["model"] = spec.ID

	prompt := firstNonEmptyTrimmed(
		gjson.GetBytes(body, "prompt").String(),
		gjson.GetBytes(body, "prompt_text").String(),
	)
	if prompt == "" {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("prompt is required")
	}
	// Convert Kling <<<image_1>>> / <<<image_2>>> references to @图片1 / @图片2 for Runway multi-ref normalization.
	prompt = klingImageRefRegex.ReplaceAllString(prompt, "@图片$1")
	out["prompt"] = prompt

	// Images: Kling supports raw base64 without data: prefix in image / image_tail / image_list / input_images.
	firstFrame := firstNonEmptyImageFromPaths(body, "image", "image_url", "first_frame_image", "prompt_image")
	endFrame := firstNonEmptyImageFromPaths(body, "image_tail", "end_frame_image", "last_frame_image")

	var refs []map[string]any
	for _, listPath := range []string{"image_list", "input_images", "reference_images"} {
		if arr := gjson.GetBytes(body, listPath); arr.Exists() && arr.IsArray() {
			for _, item := range arr.Array() {
				raw, ok := extractFlexibleOfficialImage(item)
				if !ok {
					continue
				}
				role := strings.ToLower(strings.TrimSpace(firstNonEmptyTrimmed(
					item.Get("type").String(),
					item.Get("role").String(),
				)))
				switch role {
				case "first_frame", "start_frame":
					if firstFrame == "" {
						firstFrame = raw
					}
				case "end_frame", "last_frame":
					if endFrame == "" {
						endFrame = raw
					}
				default:
					refs = append(refs, map[string]any{"url": raw, "type": "reference"})
				}
			}
		}
	}

	if opts.IsImageToVideo && firstFrame == "" && len(refs) == 0 {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("image is required for Kling image2video")
	}
	if opts.IsMultiImage && len(refs) == 0 && firstFrame == "" {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("image_list or input_images is required for Kling multi-image2video")
	}

	if firstFrame != "" {
		out["image_url"] = firstFrame
	}
	if endFrame != "" {
		out["end_frame_image"] = endFrame
	}
	if len(refs) > 0 {
		if spec.MaxImageReferences == 0 && firstFrame == "" {
			// Model does not accept reference_images array; use first image as I2V source.
			out["image_url"] = refs[0]["url"]
		} else {
			out["reference_images"] = refs
		}
	}

	// Resolution: explicit resolution > mode ("std" -> 720p, "pro" -> 1080p when supported by model)
	res := strings.TrimSpace(gjson.GetBytes(body, "resolution").String())
	if res == "" {
		mode := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "mode").String()))
		switch mode {
		case "std", "standard":
			if slices.Contains(spec.Resolutions, "720p") {
				res = "720p"
			}
		case "pro", "high":
			if slices.Contains(spec.Resolutions, "1080p") {
				res = "1080p"
			}
		}
	}
	if res != "" {
		out["resolution"] = res
	}

	if ratio := firstNonEmptyTrimmed(gjson.GetBytes(body, "aspect_ratio").String(), gjson.GetBytes(body, "ratio").String()); ratio != "" {
		out["ratio"] = ratio
	}
	if dur, ok := firstDurationFromPaths(body, "duration", "duration_seconds"); ok && dur > 0 {
		out["duration"] = dur
	}

	// Sound: Kling uses "on" / "off" string or boolean
	if sound := gjson.GetBytes(body, "sound"); sound.Exists() && sound.Type != gjson.Null && spec.SupportsAudio {
		if sound.Type == gjson.True || sound.Type == gjson.False {
			out["generate_audio"] = sound.Bool()
		} else {
			switch strings.ToLower(strings.TrimSpace(sound.String())) {
			case "on", "true", "1", "yes":
				out["generate_audio"] = true
			case "off", "false", "0", "no":
				out["generate_audio"] = false
			}
		}
	} else if audio, ok := firstBoolFromPaths(body, "generate_audio", "audio"); ok && spec.SupportsAudio {
		out["generate_audio"] = audio
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		return NormalizedOfficialVideoRequest{}, err
	}
	return NormalizedOfficialVideoRequest{
		Body:                encoded,
		Model:               spec.ID,
		FallbackIdempotency: strings.TrimSpace(gjson.GetBytes(body, "external_task_id").String()),
	}, nil
}

// ── 4. MiniMax Hailuo Official API ───────────────────────────────────────────

func normalizeMiniMaxVideoRequest(body []byte) (NormalizedOfficialVideoRequest, error) {
	out := make(map[string]any)
	model := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	if model == "" {
		model = RunwayModelMinimaxH3
	}
	spec, ok := LookupRunwayModelSpec(model)
	if !ok {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("unsupported minimax video model: %s", model)
	}
	out["model"] = spec.ID

	prompt := firstNonEmptyTrimmed(
		gjson.GetBytes(body, "prompt").String(),
		gjson.GetBytes(body, "prompt_text").String(),
	)
	if prompt == "" {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("prompt is required")
	}
	out["prompt"] = prompt

	if firstFrame := firstNonEmptyImageFromPaths(body, "first_frame_image", "image_url", "image"); firstFrame != "" {
		out["image_url"] = firstFrame
	}
	if endFrame := firstNonEmptyImageFromPaths(body, "last_frame_image", "end_frame_image"); endFrame != "" {
		out["end_frame_image"] = endFrame
	}

	// subject_reference: [{type: "character", image: ["url-or-base64", ...]}]
	var refs []map[string]any
	if subj := gjson.GetBytes(body, "subject_reference"); subj.Exists() && subj.IsArray() {
		for _, item := range subj.Array() {
			imgs := item.Get("image")
			if imgs.IsArray() {
				for _, u := range imgs.Array() {
					if raw, ok := extractFlexibleOfficialImage(u); ok {
						refs = append(refs, map[string]any{"url": raw, "type": "reference"})
					}
				}
			} else if raw, ok := extractFlexibleOfficialImage(imgs); ok {
				refs = append(refs, map[string]any{"url": raw, "type": "reference"})
			}
		}
	}
	if len(refs) > 0 && spec.MaxImageReferences > 0 {
		out["reference_images"] = refs
	}

	if res := strings.TrimSpace(gjson.GetBytes(body, "resolution").String()); res != "" {
		normRes := NormalizeRunwayResolutionToken(res)
		// Map MiniMax 1080P to 2k or 768p gracefully when MiniMax H3 spec uses 768p/2k.
		if !slices.Contains(spec.Resolutions, normRes) {
			switch normRes {
			case "1080p":
				if slices.Contains(spec.Resolutions, "2k") {
					normRes = "2k"
				} else if slices.Contains(spec.Resolutions, "768p") {
					normRes = "768p"
				}
			case "720p":
				if slices.Contains(spec.Resolutions, "768p") {
					normRes = "768p"
				}
			}
		}
		out["resolution"] = normRes
	}
	if ratio := firstNonEmptyTrimmed(gjson.GetBytes(body, "aspect_ratio").String(), gjson.GetBytes(body, "ratio").String()); ratio != "" {
		out["ratio"] = ratio
	}
	if dur, ok := firstDurationFromPaths(body, "duration", "duration_seconds"); ok && dur > 0 {
		out["duration"] = dur
	}
	if seed, ok := firstInt64FromPaths(body, "seed"); ok && seed >= 0 && spec.SupportsSeed {
		out["seed"] = seed
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		return NormalizedOfficialVideoRequest{}, err
	}
	return NormalizedOfficialVideoRequest{Body: encoded, Model: spec.ID}, nil
}

// ── 5. Google Veo Official LRO API ───────────────────────────────────────────

func normalizeGoogleVeoVideoRequest(body []byte, routeModel string) (NormalizedOfficialVideoRequest, error) {
	out := make(map[string]any)
	model := firstNonEmptyTrimmed(routeModel, gjson.GetBytes(body, "model").String())
	if model == "" {
		model = RunwayModelVeo31
	}
	spec, ok := LookupRunwayModelSpec(model)
	if !ok {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("unsupported veo model: %s", model)
	}
	out["model"] = spec.ID

	inst := gjson.GetBytes(body, "instances.0")
	prompt := firstNonEmptyTrimmed(
		inst.Get("prompt").String(),
		gjson.GetBytes(body, "prompt").String(),
	)
	if prompt == "" {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("instances[0].prompt is required")
	}
	out["prompt"] = prompt

	if img := inst.Get("image"); img.Exists() && img.Type != gjson.Null {
		if raw, ok := extractGoogleVeoImage(img); ok {
			out["image_url"] = raw
		}
	}
	if lastFrame := inst.Get("lastFrame"); lastFrame.Exists() && lastFrame.Type != gjson.Null {
		if raw, ok := extractGoogleVeoImage(lastFrame); ok {
			out["end_frame_image"] = raw
		}
	}
	if refArr := inst.Get("referenceImages"); refArr.Exists() && refArr.IsArray() {
		var refs []map[string]any
		for _, item := range refArr.Array() {
			target := item.Get("image")
			if !target.Exists() {
				target = item
			}
			if raw, ok := extractGoogleVeoImage(target); ok {
				refs = append(refs, map[string]any{"url": raw, "type": "reference"})
			}
		}
		if len(refs) > 0 && spec.MaxImageReferences > 0 {
			out["reference_images"] = refs
		}
	}

	params := gjson.GetBytes(body, "parameters")
	if res := strings.TrimSpace(params.Get("resolution").String()); res != "" {
		out["resolution"] = res
	}
	if ratio := firstNonEmptyTrimmed(params.Get("aspectRatio").String(), params.Get("aspect_ratio").String()); ratio != "" {
		out["ratio"] = ratio
	}
	if dur, ok := firstDurationFromPaths(body, "parameters.durationSeconds", "parameters.duration_seconds", "parameters.duration", "duration"); ok && dur > 0 {
		out["duration"] = dur
	}
	if audio, ok := firstBoolFromPaths(body, "parameters.generateAudio", "parameters.generate_audio", "generate_audio"); ok && spec.SupportsAudio {
		out["generate_audio"] = audio
	}
	if seed, ok := firstInt64FromPaths(body, "parameters.seed", "seed"); ok && seed >= 0 && spec.SupportsSeed {
		out["seed"] = seed
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		return NormalizedOfficialVideoRequest{}, err
	}
	return NormalizedOfficialVideoRequest{Body: encoded, Model: spec.ID}, nil
}

func extractGoogleVeoImage(val gjson.Result) (string, bool) {
	if val.IsObject() {
		if b64 := strings.TrimSpace(val.Get("bytesBase64Encoded").String()); b64 != "" {
			mimeType := strings.TrimSpace(val.Get("mimeType").String())
			if mimeType == "" {
				mimeType = sniffImageMIMETypeFromBase64(b64)
			}
			if mimeType == "" {
				mimeType = "image/jpeg"
			}
			if strings.HasPrefix(strings.ToLower(b64), "data:") {
				return b64, true
			}
			return "data:" + mimeType + ";base64," + b64, true
		}
		if uri := firstNonEmptyTrimmed(val.Get("url").String(), val.Get("uri").String(), val.Get("gcsUri").String(), val.Get("image_url").String()); uri != "" {
			return normalizePossibleRawBase64Image(uri), true
		}
	}
	return extractFlexibleOfficialImage(val)
}

// ── 6. Lightricks LTX Official API ───────────────────────────────────────────

func normalizeLTXVideoRequest(body []byte) (NormalizedOfficialVideoRequest, error) {
	out := make(map[string]any)
	model := firstNonEmptyTrimmed(gjson.GetBytes(body, "model").String(), RunwayModelLTX25Pro)
	spec, ok := LookupRunwayModelSpec(model)
	if !ok {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("unsupported ltx video model: %s", model)
	}
	out["model"] = spec.ID

	prompt := firstNonEmptyTrimmed(
		gjson.GetBytes(body, "prompt").String(),
		gjson.GetBytes(body, "prompt_text").String(),
	)
	if prompt == "" {
		return NormalizedOfficialVideoRequest{}, fmt.Errorf("prompt is required")
	}
	out["prompt"] = prompt

	if img := firstNonEmptyImageFromPaths(body, "image", "image_uri", "image_url", "first_frame_image", "prompt_image"); img != "" {
		out["image_url"] = img
	}
	if endImg := firstNonEmptyImageFromPaths(body, "end_image", "end_image_uri", "end_frame_image", "last_frame_image"); endImg != "" {
		out["end_frame_image"] = endImg
	}

	rawRes := strings.TrimSpace(gjson.GetBytes(body, "resolution").String())
	rawRatio := firstNonEmptyTrimmed(gjson.GetBytes(body, "aspect_ratio").String(), gjson.GetBytes(body, "ratio").String())
	if rawRes != "" {
		parsedRes, parsedRatio := parseRunwaySizeHint(rawRes)
		if parsedRes != "" {
			out["resolution"] = parsedRes
		} else {
			out["resolution"] = rawRes
		}
		if rawRatio == "" && parsedRatio != "" {
			rawRatio = parsedRatio
		}
	}
	if rawRatio != "" {
		out["ratio"] = rawRatio
	}
	if dur, ok := firstDurationFromPaths(body, "duration", "duration_seconds"); ok && dur > 0 {
		out["duration"] = dur
	}
	if audio, ok := firstBoolFromPaths(body, "generate_audio", "audio"); ok && spec.SupportsAudio {
		out["generate_audio"] = audio
	}
	if fps, ok := firstInt64FromPaths(body, "fps"); ok && fps > 0 && spec.SupportsFPS {
		out["fps"] = int(fps)
	}
	if seed, ok := firstInt64FromPaths(body, "seed"); ok && seed >= 0 && spec.SupportsSeed {
		out["seed"] = seed
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		return NormalizedOfficialVideoRequest{}, err
	}
	return NormalizedOfficialVideoRequest{Body: encoded, Model: spec.ID}, nil
}

// ── Shared helpers ───────────────────────────────────────────────────────────

func firstNonEmptyTrimmed(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func firstNonEmptyImageFromPaths(body []byte, paths ...string) string {
	for _, p := range paths {
		val := gjson.GetBytes(body, p)
		if !val.Exists() || val.Type == gjson.Null {
			continue
		}
		if raw, ok := extractFlexibleOfficialImage(val); ok {
			return raw
		}
	}
	return ""
}

func extractFlexibleOfficialImage(val gjson.Result) (string, bool) {
	if !val.Exists() || val.Type == gjson.Null {
		return "", false
	}
	if val.Type == gjson.String {
		s := strings.TrimSpace(val.String())
		if s == "" {
			return "", false
		}
		return normalizePossibleRawBase64Image(s), true
	}
	if val.IsObject() {
		for _, key := range []string{"url", "data_url", "image_url", "image", "uri", "prompt_image"} {
			child := val.Get(key)
			if !child.Exists() || child.Type == gjson.Null {
				continue
			}
			if child.Type == gjson.String {
				if s := strings.TrimSpace(child.String()); s != "" {
					return normalizePossibleRawBase64Image(s), true
				}
			} else if child.IsObject() {
				if nested := strings.TrimSpace(child.Get("url").String()); nested != "" {
					return normalizePossibleRawBase64Image(nested), true
				}
			}
		}
	}
	return "", false
}

// normalizePossibleRawBase64Image upgrades raw base64 image strings (as accepted
// by Kling's `image` / `image_tail` fields) into standard data:image/...;base64,... URLs.
func normalizePossibleRawBase64Image(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "data:") {
		return s
	}
	// Strip whitespace/newlines often inserted by base64 encoders and test header bytes.
	cleaned := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	if len(cleaned) < 24 {
		return s
	}
	mimeType := sniffImageMIMETypeFromBase64(cleaned)
	if mimeType == "" {
		return s
	}
	return "data:" + mimeType + ";base64," + cleaned
}

func sniffImageMIMETypeFromBase64(b64 string) string {
	sampleLen := len(b64)
	if sampleLen > 32 {
		sampleLen = 32
	}
	sampleLen = (sampleLen / 4) * 4
	if sampleLen < 8 {
		return ""
	}
	decoded, err := base64.StdEncoding.DecodeString(b64[:sampleLen])
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(b64[:sampleLen])
		if err != nil {
			return ""
		}
	}
	if len(decoded) >= 8 && decoded[0] == 0x89 && decoded[1] == 'P' && decoded[2] == 'N' && decoded[3] == 'G' {
		return "image/png"
	}
	if len(decoded) >= 3 && decoded[0] == 0xFF && decoded[1] == 0xD8 && decoded[2] == 0xFF {
		return "image/jpeg"
	}
	if len(decoded) >= 12 && string(decoded[0:4]) == "RIFF" && string(decoded[8:12]) == "WEBP" {
		return "image/webp"
	}
	if len(decoded) >= 4 && string(decoded[0:4]) == "GIF8" {
		return "image/gif"
	}
	return ""
}

func firstDurationFromPaths(body []byte, paths ...string) (int, bool) {
	for _, p := range paths {
		v := gjson.GetBytes(body, p)
		if !v.Exists() || v.Type == gjson.Null {
			continue
		}
		switch v.Type {
		case gjson.Number:
			if n := int(v.Int()); n > 0 {
				return n, true
			}
		case gjson.String:
			s := strings.TrimSuffix(strings.TrimSpace(strings.ToLower(v.String())), "s")
			if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n > 0 {
				return n, true
			}
		}
	}
	return 0, false
}

func firstInt64FromPaths(body []byte, paths ...string) (int64, bool) {
	for _, p := range paths {
		v := gjson.GetBytes(body, p)
		if !v.Exists() || v.Type == gjson.Null {
			continue
		}
		if v.Type == gjson.Number {
			return v.Int(), true
		}
		if v.Type == gjson.String {
			if n, err := strconv.ParseInt(strings.TrimSpace(v.String()), 10, 64); err == nil {
				return n, true
			}
		}
	}
	return 0, false
}

func firstBoolFromPaths(body []byte, paths ...string) (bool, bool) {
	for _, p := range paths {
		v := gjson.GetBytes(body, p)
		if !v.Exists() || v.Type == gjson.Null {
			continue
		}
		if v.Type == gjson.True || v.Type == gjson.False {
			return v.Bool(), true
		}
		if v.Type == gjson.String {
			if b, err := strconv.ParseBool(strings.ToLower(strings.TrimSpace(v.String()))); err == nil {
				return b, true
			}
		}
	}
	return false, false
}
