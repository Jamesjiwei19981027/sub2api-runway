package handler

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

var (
	validDocsHostPattern          = regexp.MustCompile(`^[a-zA-Z0-9.-]+(:[0-9]{1,5})?$`)
	docsPublicVideoPricingMu      sync.RWMutex
	docsPublicVideoPricingFetcher func(ctx context.Context) map[string]map[string]float64
)

// SetDocsPublicVideoPricingProvider injects the live public (non-exclusive) video pricing lookup
// used by /docs catalog, /llms.txt, and /api/v1/docs/agent.md.
func SetDocsPublicVideoPricingProvider(fn func(ctx context.Context) map[string]map[string]float64) {
	docsPublicVideoPricingMu.Lock()
	defer docsPublicVideoPricingMu.Unlock()
	docsPublicVideoPricingFetcher = fn
}

func currentPublicVideoPricing(ctx context.Context) map[string]map[string]float64 {
	docsPublicVideoPricingMu.RLock()
	fn := docsPublicVideoPricingFetcher
	docsPublicVideoPricingMu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(ctx)
}

func formatDocsCompactUSD(v float64) string {
	s := fmt.Sprintf("%.6f", v)
	s = strings.TrimRight(s, "0")
	if strings.HasSuffix(s, ".") {
		return s + "00"
	}
	parts := strings.SplitN(s, ".", 2)
	if len(parts) == 2 && len(parts[1]) < 2 {
		return s + strings.Repeat("0", 2-len(parts[1]))
	}
	return s
}

// DocsVideoModelItem describes a video model for the public developer documentation catalog.
type DocsVideoModelItem struct {
	ID                         string   `json:"id"`
	DisplayName                string   `json:"display_name"`
	Provider                   string   `json:"provider"`
	Aliases                    []string `json:"aliases,omitempty"`
	Resolutions                []string `json:"resolutions"`
	DefaultResolution          string   `json:"default_resolution"`
	Ratios                     []string `json:"ratios"`
	DefaultRatio               string   `json:"default_ratio"`
	MinDuration                int      `json:"min_duration"`
	MaxDuration                int      `json:"max_duration"`
	AllowedDurations           []int    `json:"allowed_durations,omitempty"`
	DefaultDuration            int      `json:"default_duration"`
	SupportsTextToVideo        bool     `json:"supports_text_to_video"`
	SupportsImageToVideo       bool     `json:"supports_image_to_video"`
	SupportsEndFrame           bool     `json:"supports_end_frame"`
	EndFrameRequiresFirstFrame bool     `json:"end_frame_requires_first_frame"`
	MaxImageReferences         int      `json:"max_image_references"`
	AllowsFramesWithReferences bool     `json:"allows_frames_with_references"`
	SupportsAudio              bool     `json:"supports_audio"`
	DefaultAudio               bool     `json:"default_audio"`
	SupportsFPS                bool     `json:"supports_fps"`
	AllowedFPS                 []int    `json:"allowed_fps,omitempty"`
	DefaultFPS                 int      `json:"default_fps,omitempty"`
	SupportsOutputFormat       bool     `json:"supports_output_format"`
	OutputFormats              []string `json:"output_formats,omitempty"`
	DefaultOutputFormat        string   `json:"default_output_format,omitempty"`
	SupportsSeed               bool               `json:"supports_seed"`
	SupportsHDR                bool               `json:"supports_hdr"`
	PricingUSDPerSecond        map[string]float64 `json:"pricing_usd_per_second,omitempty"`
	PricingFormula             string             `json:"pricing_formula,omitempty"`
}

// DocsVideoProtocolItem describes an officially compatible video API protocol.
type DocsVideoProtocolItem struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Vendor         string   `json:"vendor"`
	CreatePaths    []string `json:"create_paths"`
	StatusPaths    []string `json:"status_paths"`
	DownloadPaths  []string `json:"download_paths,omitempty"`
	ExampleModels  []string `json:"example_models"`
	SummaryZh      string   `json:"summary_zh"`
	SummaryEn      string   `json:"summary_en"`
}

// DocsPolicySummary exposes public platform content safety boundaries and tiered penalty rules.
type DocsPolicySummary struct {
	Enabled             bool    `json:"enabled"`
	WarningThreshold    int     `json:"warning_threshold"`
	Tier1Multiplier     float64 `json:"tier1_multiplier"`
	Tier2Multiplier     float64 `json:"tier2_multiplier"`
	TextBasePenaltyUSD  float64 `json:"text_base_penalty_usd"`
	ImageBasePenaltyUSD float64 `json:"image_base_penalty_usd"`
	VideoBasePenaltyUSD float64 `json:"video_base_penalty_usd"`
	NonRefundable       bool    `json:"non_refundable"`
}

// DocsCatalogResponse is the JSON payload returned by GET /api/v1/docs/catalog.
type DocsCatalogResponse struct {
	BaseURL          string                  `json:"base_url"`
	LLMsTxtURL       string                  `json:"llms_txt_url"`
	AgentMarkdownURL string                  `json:"agent_md_url"`
	VideoEstimateURL string                  `json:"video_estimate_url"`
	VideoPricingURL  string                  `json:"video_pricing_url"`
	VideoModelCount  int                     `json:"video_model_count"`
	VideoModels      []DocsVideoModelItem    `json:"video_models"`
	VideoProtocols   []DocsVideoProtocolItem `json:"video_protocols"`
	ContentPolicy    DocsPolicySummary       `json:"content_policy"`
}

func currentPublicPolicyPenaltyConfig(c *gin.Context) service.PolicyPenaltyConfig {
	if svc := service.DefaultPolicyPenaltyService(); svc != nil && c != nil && c.Request != nil {
		return svc.GetConfig(c.Request.Context())
	}
	return service.DefaultPolicyPenaltyConfig()
}

// resolvePublicBaseURL computes a safe public scheme://host[:port] base URL from the incoming request.
func resolvePublicBaseURL(c *gin.Context) string {
	host := strings.TrimSpace(c.GetHeader("X-Forwarded-Host"))
	if idx := strings.Index(host, ","); idx >= 0 {
		host = strings.TrimSpace(host[:idx])
	}
	if host == "" && c.Request != nil {
		host = strings.TrimSpace(c.Request.Host)
	}
	if !validDocsHostPattern.MatchString(host) || strings.Contains(host, "..") {
		return "https://your-gateway-domain"
	}

	proto := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")))
	if idx := strings.Index(proto, ","); idx >= 0 {
		proto = strings.TrimSpace(proto[:idx])
	}
	if proto != "http" && proto != "https" {
		if c.Request != nil && c.Request.TLS != nil {
			proto = "https"
		} else if strings.HasPrefix(host, "127.0.0.1") || strings.HasPrefix(host, "localhost") {
			proto = "http"
		} else {
			proto = "https"
		}
	}
	return proto + "://" + host
}

// ServeLLMsTxt serves GET /llms.txt so AI coding agents can fetch and immediately understand
// every endpoint, video official protocol, multimodal audio/video API, and model parameter.
func ServeLLMsTxt(c *gin.Context) {
	baseURL := resolvePublicBaseURL(c)
	doc := BuildAgentDocsMarkdownWithContext(c.Request.Context(), baseURL)
	c.Header("Content-Type", "text/markdown; charset=utf-8")
	c.Header("Cache-Control", "public, max-age=60")
	c.Header("Vary", "Host, X-Forwarded-Host, X-Forwarded-Proto")
	c.String(http.StatusOK, doc)
}

// ServeAgentDocsMarkdown serves GET /api/v1/docs/agent.md (optional ?download=1 for file download).
func ServeAgentDocsMarkdown(c *gin.Context) {
	baseURL := resolvePublicBaseURL(c)
	doc := BuildAgentDocsMarkdownWithContext(c.Request.Context(), baseURL)
	c.Header("Content-Type", "text/markdown; charset=utf-8")
	c.Header("Cache-Control", "public, max-age=60")
	c.Header("Vary", "Host, X-Forwarded-Host, X-Forwarded-Proto")
	if c.Query("download") == "1" || strings.EqualFold(c.Query("download"), "true") {
		c.Header("Content-Disposition", `attachment; filename="api-agent-guide.md"`)
	}
	c.String(http.StatusOK, doc)
}

// ServeDocsCatalog serves GET /api/v1/docs/catalog with live model specs, public video pricing, and protocol metadata.
func ServeDocsCatalog(c *gin.Context) {
	baseURL := resolvePublicBaseURL(c)
	specs := service.AllRunwayModelSpecs()
	publicPrices := currentPublicVideoPricing(c.Request.Context())
	items := make([]DocsVideoModelItem, 0, len(specs))
	for _, s := range specs {
		var modelPrices map[string]float64
		formula := ""
		if pm := publicPrices[s.ID]; len(pm) > 0 {
			for res, price := range pm {
				if price < 0 || math.IsNaN(price) || math.IsInf(price, 0) {
					continue
				}
				if modelPrices == nil {
					modelPrices = make(map[string]float64, len(pm))
				}
				modelPrices[res] = price
			}
			if len(modelPrices) > 0 {
				formula = "duration_seconds * usd_per_second"
			}
		}
		items = append(items, DocsVideoModelItem{
			ID:                         s.ID,
			DisplayName:                s.DisplayName,
			Provider:                   s.Provider,
			Aliases:                    append([]string(nil), s.Aliases...),
			Resolutions:                append([]string(nil), s.Resolutions...),
			DefaultResolution:          s.DefaultResolution,
			Ratios:                     append([]string(nil), s.Ratios...),
			DefaultRatio:               s.DefaultRatio,
			MinDuration:                s.MinDuration,
			MaxDuration:                s.MaxDuration,
			AllowedDurations:           append([]int(nil), s.AllowedDurations...),
			DefaultDuration:            s.DefaultDuration,
			SupportsTextToVideo:        s.SupportsTextToVideo,
			SupportsImageToVideo:       s.SupportsImageToVideo,
			SupportsEndFrame:           s.SupportsEndFrame,
			EndFrameRequiresFirstFrame: s.EndFrameRequiresFirstFrame,
			MaxImageReferences:         s.MaxImageReferences,
			AllowsFramesWithReferences: s.AllowsFramesWithReferences,
			SupportsAudio:              s.SupportsAudio,
			DefaultAudio:               s.DefaultAudio,
			SupportsFPS:                s.SupportsFPS,
			AllowedFPS:                 append([]int(nil), s.AllowedFPS...),
			DefaultFPS:                 s.DefaultFPS,
			SupportsOutputFormat:       s.SupportsOutputFormat,
			OutputFormats:              append([]string(nil), s.OutputFormats...),
			DefaultOutputFormat:        s.DefaultOutputFormat,
			SupportsSeed:               s.SupportsSeed,
			SupportsHDR:                s.SupportsHDR,
			PricingUSDPerSecond:        modelPrices,
			PricingFormula:             formula,
		})
	}

	policyCfg := currentPublicPolicyPenaltyConfig(c)
	c.Header("Cache-Control", "public, max-age=60")
	c.Header("Vary", "Host, X-Forwarded-Host, X-Forwarded-Proto")
	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": DocsCatalogResponse{
			BaseURL:          baseURL,
			LLMsTxtURL:       baseURL + "/llms.txt",
			AgentMarkdownURL: baseURL + "/api/v1/docs/agent.md",
			VideoEstimateURL: baseURL + "/v1/videos/estimate",
			VideoPricingURL:  baseURL + "/v1/videos/pricing",
			VideoModelCount:  len(items),
			VideoModels:      items,
			VideoProtocols:   buildDocsVideoProtocols(),
			ContentPolicy: DocsPolicySummary{
				Enabled:             policyCfg.Enabled,
				WarningThreshold:    policyCfg.WarningThreshold,
				Tier1Multiplier:     policyCfg.Tier1Multiplier,
				Tier2Multiplier:     policyCfg.Tier2Multiplier,
				TextBasePenaltyUSD:  policyCfg.TextBasePenaltyUSD,
				ImageBasePenaltyUSD: policyCfg.ImageBasePenaltyUSD,
				VideoBasePenaltyUSD: policyCfg.VideoBasePenaltyUSD,
				NonRefundable:       true,
			},
		},
	})
}

func buildDocsVideoProtocols() []DocsVideoProtocolItem {
	return []DocsVideoProtocolItem{
		{
			ID:            "dashscope",
			Name:          "HappyWan / Wan (阿里云百炼 DashScope)",
			Vendor:        "Alibaba",
			CreatePaths:   []string{"POST /api/v1/services/aigc/video-generation/video-synthesis", "POST /api/v1/videos/tasks"},
			StatusPaths:   []string{"GET /api/v1/tasks/{task_id}", "GET /api/v1/videos/tasks/{task_id}"},
			DownloadPaths: []string{"GET /v1/videos/{task_id}/content"},
			ExampleModels: []string{"happywan", "happywan_prime", "wan_3_0", "wan_3_0_prime", "wan_2_6", "wan_2_6_flash", "happyhorse_1_0", "wan3.0-t2v", "wan2.6-i2v"},
			SummaryZh:     "完整兼容阿里云百炼 DashScope / HappyWan 嵌套报文（input.prompt / input.media / input.img_url / parameters.size 如 1280*720），返回 output.task_id / output.task_status / output.video_url。",
			SummaryEn:     "Native Alibaba DashScope / HappyWan nested payload (input.prompt, input.media, input.img_url, parameters.size like 1280*720) with output.task_id / output.task_status / output.video_url.",
		},
		{
			ID:            "ark",
			Name:          "Seedance (火山引擎方舟 Ark)",
			Vendor:        "ByteDance",
			CreatePaths:   []string{"POST /api/v3/contents/generations/tasks", "POST /v3/contents/generations/tasks"},
			StatusPaths:   []string{"GET /api/v3/contents/generations/tasks/{task_id}", "GET /v3/contents/generations/tasks/{task_id}"},
			DownloadPaths: []string{"GET /v1/videos/{task_id}/content"},
			ExampleModels: []string{"seedance-2-5", "seedance-2-5-flash", "seedance-2", "seedance-2-fast", "seedance-2-mini", "doubao-seedance-2-5"},
			SummaryZh:     "完整兼容火山方舟 Ark content[] 数组结构、first_frame / last_frame / reference_image 角色与命令行后缀参数（--rs / --rt / --dur / --seed），返回 content.video_url。",
			SummaryEn:     "Native Volcengine Ark content[] array format, first_frame / last_frame / reference_image roles, and CLI flag suffixes (--rs / --rt / --dur / --seed), returning content.video_url.",
		},
		{
			ID:            "kling",
			Name:          "Kling AI (快手可灵官方)",
			Vendor:        "Kling AI",
			CreatePaths:   []string{"POST /v1/videos/text2video", "POST /v1/videos/image2video", "POST /v1/videos/multi-image2video", "POST /v1/videos/omni-video"},
			StatusPaths:   []string{"GET /v1/videos/text2video/{task_id}", "GET /v1/videos/image2video/{task_id}", "GET /v1/videos/multi-image2video/{task_id}", "GET /v1/videos/omni-video/{task_id}"},
			DownloadPaths: []string{"GET /v1/videos/{task_id}/content"},
			ExampleModels: []string{"kling_4", "kling_4_flash", "kling_3_0_pro", "kling_3_0_standard", "kling_o3_pro", "kling_2_6_pro", "kling-v4", "kling-v3", "kling-v3-omni"},
			SummaryZh:     "完整兼容可灵官方 model_name、纯 Base64 图片（自动识别 MIME）、image_tail、image_list、<<<image_1>>> 引用与 mode/sound 字段，返回 {code:0, data:{task_status, task_result:{videos:[{url}]}}}。",
			SummaryEn:     "Native Kling model_name, raw Base64 images (auto MIME sniffing), image_tail, image_list, <<<image_1>>> references, and mode/sound fields, returning {code:0, data:{task_status, task_result:{videos:[{url}]}}}.",
		},
		{
			ID:            "minimax",
			Name:          "MiniMax Hailuo (海螺官方)",
			Vendor:        "MiniMax",
			CreatePaths:   []string{"POST /v1/video_generation"},
			StatusPaths:   []string{"GET /v1/query/video_generation?task_id={task_id}"},
			DownloadPaths: []string{"GET /v1/files/retrieve?file_id={file_id}", "GET /v1/videos/{task_id}/content"},
			ExampleModels: []string{"minimax_hailuo_3_0", "minimax_h3_highspeed", "minimax_h3_lite", "minimax_h3_max", "MiniMax-Hailuo-3.0", "MiniMax-H3"},
			SummaryZh:     "完整兼容海螺官方 first_frame_image / last_frame_image / subject_reference 与 768P/1080P/2K 分辨率，配套 /v1/query/video_generation 和 /v1/files/retrieve。",
			SummaryEn:     "Native MiniMax Hailuo first_frame_image / last_frame_image / subject_reference and 768P/1080P/2K tiers with /v1/query/video_generation and /v1/files/retrieve.",
		},
		{
			ID:            "veo",
			Name:          "Google Veo (Vertex / Gemini LRO)",
			Vendor:        "Google",
			CreatePaths:   []string{"POST /v1beta/models/{model}:predictLongRunning"},
			StatusPaths:   []string{"GET /v1beta/operations/{task_id}"},
			DownloadPaths: []string{"GET /v1/videos/{task_id}/content"},
			ExampleModels: []string{"veo3_1", "veo-3.1-generate-preview", "gemini_omni_1_2_flash", "gemini_omni_1_1_flash"},
			SummaryZh:     "完整兼容 Google Veo LRO 格式（instances[0].prompt / image.bytesBase64Encoded / parameters.aspectRatio & durationSeconds），轮询返回 done + generateVideoResponse。",
			SummaryEn:     "Native Google Veo LRO format (instances[0].prompt, image.bytesBase64Encoded, parameters.aspectRatio & durationSeconds) with done + generateVideoResponse polling.",
		},
		{
			ID:            "ltx",
			Name:          "Lightricks LTX (官方)",
			Vendor:        "Lightricks",
			CreatePaths:   []string{"POST /v1/text-to-video", "POST /v1/image-to-video"},
			StatusPaths:   []string{"GET /v1/tasks/{task_id}", "GET /v1/videos/{task_id}"},
			DownloadPaths: []string{"GET /v1/videos/{task_id}/content"},
			ExampleModels: []string{"ltx_2_5_pro", "ltx_2_5_fast", "ltx-video-2.5-pro", "ltx-video-2.5-fast"},
			SummaryZh:     "完整兼容 LTX 像素分辨率（如 1920x1080）、image_uri / end_image、fps 与 generate_audio 字段，返回 outputs:[{url}]。",
			SummaryEn:     "Native LTX pixel resolution (e.g. 1920x1080), image_uri / end_image, fps, and generate_audio fields returning outputs:[{url}].",
		},
		{
			ID:            "openai_runway",
			Name:          "Runway 官方 & OpenAI / xAI 统一接口",
			Vendor:        "Runway / OpenAI / xAI",
			CreatePaths:   []string{"POST /v1/videos", "POST /v1/text_to_video", "POST /v1/image_to_video"},
			StatusPaths:   []string{"GET /v1/videos/{task_id}", "GET /v1/tasks/{task_id}"},
			DownloadPaths: []string{"GET /v1/videos/{task_id}/content"},
			ExampleModels: []string{"gen4.5", "gen4", "gen4_turbo", "xai_video_generation_1_5", "flux_3_video", "seedance-2-5", "happywan"},
			SummaryZh:     fmt.Sprintf("一套统一接口可调用全部 %d 个视频模型；支持 first_frame_image / end_frame_image / reference_images（配合 @图片1 引用），轮询完成可直接 GET /v1/videos/{id}/content 下载 MP4。", len(service.AllRunwayModelSpecs())),
			SummaryEn:     fmt.Sprintf("Unified endpoint that works across all %d video models with first_frame_image / end_frame_image / reference_images (@Image 1) and direct MP4 download via GET /v1/videos/{id}/content.", len(service.AllRunwayModelSpecs())),
		},
	}
}

// BuildAgentDocsMarkdown constructs a concise, zero-ambiguity Markdown reference optimized for
// AI coding agents (Codex, Claude Code, Antigravity, WorkBuddy, Cursor, etc.) and human developers.
func BuildAgentDocsMarkdown(baseURL string) string {
	return BuildAgentDocsMarkdownWithContext(context.Background(), baseURL)
}

// BuildAgentDocsMarkdownWithContext builds the Markdown reference using the caller's context for live policy config lookup.
func BuildAgentDocsMarkdownWithContext(ctx context.Context, baseURL string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "https://your-gateway-domain"
	}
	if ctx == nil {
		ctx = context.Background()
	}

	specs := service.AllRunwayModelSpecs()
	publicPrices := currentPublicVideoPricing(ctx)
	policyCfg := service.DefaultPolicyPenaltyConfig()
	if svc := service.DefaultPolicyPenaltyService(); svc != nil {
		policyCfg = svc.GetConfig(ctx)
	}
	var b strings.Builder

	policySection := `All endpoints (**Text Chat, Image Generation, and Video Generation**) enforce content safety and anti-jailbreak boundaries. Explicit NSFW / pornography, jailbreak attempts, minor exploitation, extreme violence, and illegal content are strictly prohibited. Normal compliant requests that fail due to upstream network timeouts, rate limits, or 5xx outages remain **100% auto-refunded**.`
	if policyCfg.Enabled {
		tier1Str := service.FormatPenaltyMultiplier(policyCfg.Tier1Multiplier)
		tier2Str := service.FormatPenaltyMultiplier(policyCfg.Tier2Multiplier)
		policySection = fmt.Sprintf(`All endpoints (**Text Chat, Image Generation, and Video Generation**) enforce strict content safety and anti-jailbreak protection across both **platform pre-audit** and **upstream provider safety filters** (merged per user account):

- **Strictly Prohibited**: Explicit pornography / NSFW nudity & sexual acts, jailbreak / safety-bypass prompts (e.g. DAN / bypass NSFW filter / 破限越狱), child exploitation / minor sexualization, extreme violence/gore, illegal content, and non-consensual celebrity deepfakes.
- **Tiered Non-Refundable Penalty Rules**:
  - **Violations 1 to %d**: Charged at **%sx** of the request cost (**NO REFUND**).
  - **On Violation #%d**: A formal **warning email** is automatically sent to the account's registered email address.
  - **Beyond %d Violations (Violation #%d and above)**: Every subsequent violation is charged at **%sx** (**NO REFUND**).
  - **Base Cost Reference**: Video tasks use the exact estimated task cost; pre-blocked text/image requests use the platform base penalty ($%.2f / $%.2f) multiplied by %sx or %sx.
- **Transient Upstream Errors**: Normal compliant requests that fail due to upstream network timeouts, rate limits, or 5xx outages are **NOT** counted as violations and remain **100%% auto-refunded**.`,
			policyCfg.WarningThreshold, tier1Str,
			policyCfg.WarningThreshold,
			policyCfg.WarningThreshold, policyCfg.WarningThreshold+1, tier2Str,
			policyCfg.TextBasePenaltyUSD, policyCfg.ImageBasePenaltyUSD, tier1Str, tier2Str,
		)
	}

	fmt.Fprintf(&b, `# API Gateway Developer & AI Agent Guide

> Machine-readable endpoint: `+"`%s/llms.txt`"+`
> Downloadable Markdown: `+"`%s/api/v1/docs/agent.md?download=1`"+`
> Structured JSON Catalog: `+"`%s/api/v1/docs/catalog`"+`

## 0. Content Safety Boundaries & Non-Refundable Tiered Penalty Policy (MUST READ)

%s

---

## 1. Base URL & Authentication

- **Base URL**: `+"`%s`"+`
- **Auth Header** (OpenAI / Video / Multimodal): `+"`Authorization: Bearer <YOUR_API_KEY>`"+`
- **Anthropic Messages Header**: `+"`x-api-key: <YOUR_API_KEY>`"+` (or `+"`Authorization: Bearer <YOUR_API_KEY>`"+`)
- **Gemini / Veo Header**: `+"`x-goog-api-key: <YOUR_API_KEY>`"+` (or `+"`Authorization: Bearer <YOUR_API_KEY>`"+`)
- **Discover Models & Live Video Pricing for Your Key FIRST**:
  `+"```bash"+`
  curl -sS "%s/v1/models" -H "Authorization: Bearer $API_KEY"
  `+"```"+`
  Different API keys may be bound to different groups (text/code, image, or video). Always inspect `+"`GET /v1/models`"+` first instead of guessing model IDs; video models include a `+"`pricing.per_second_usd`"+` object showing your key's exact per-second USD rates.

---

## 2. Text & Code Generation

| Protocol | Endpoint | Streaming | Typical Clients |
| :--- | :--- | :---: | :--- |
| OpenAI Responses (Recommended) | `+"`POST %s/v1/responses`"+` | Yes (`+"`stream: true`"+`) | Codex CLI, OpenAI SDK, Agents |
| OpenAI Chat Completions | `+"`POST %s/v1/chat/completions`"+` | Yes (`+"`stream: true`"+`) | Chat clients, Python/Node SDK |
| Anthropic Messages | `+"`POST %s/v1/messages`"+` | Yes (`+"`stream: true`"+`) | Claude Code, Anthropic SDK |
| Google Gemini | `+"`POST %s/v1beta/models/{model}:generateContent`"+` | `+"`:streamGenerateContent?alt=sse`"+` | Gemini SDK |

---

## 3. Multimodal Audio & Video Understanding (Audio MP3/WAV + Video Frame Extraction)

This gateway natively supports **all 4 multimodal understanding workflows** with both `+"`stream: true`"+` and `+"`stream: false`"+`:

- **Recommended Model for Audio + Vision + Video**: `+"`gpt-6.3-astra`"+` (supports native audio + multi-image video frame understanding).
- **Other Vision Models (Images & Video Frames)**: `+"`gpt-6.2-astra`"+`, `+"`gpt-6.2-sol`"+`, `+"`gpt-6.1-sol`"+`, `+"`gpt-6-astra`"+`.
- **Audio Formats**: MP3 (`+"`audio/mpeg`"+`), WAV (`+"`audio/wav`"+`), OGG, FLAC, M4A, WEBM via Base64 data URI, `+"`input_audio:{data,format}`"+`, or public HTTPS URL. The gateway automatically normalizes MP3 MIME to `+"`audio/mpeg`"+` and translates between Chat Completions and Responses formats.
- **Video Understanding**: Pass `+"`video_url`"+` / `+"`input_video`"+` (MP4/WebM/MOV/GIF data URI or public HTTPS URL, optional `+"`max_frames`"+` 1-12, default 6) and the gateway automatically extracts evenly spaced keyframes into chronological `+"`input_image`"+` / `+"`image_url`"+` parts — OR pre-extract frames locally with ffmpeg and send multiple images directly.

### 3.1 Responses API — Audio Understanding (`+"`POST /v1/responses`"+`)
`+"```json"+`
{
  "model": "gpt-6.3-astra",
  "stream": true,
  "input": [
    {
      "role": "user",
      "content": [
        { "type": "input_text", "text": "请听这段音频并准确总结内容。" },
        { "type": "input_audio", "audio_url": "data:audio/mpeg;base64,<BASE64_MP3>" }
      ]
    }
  ]
}
`+"```"+`

### 3.2 Chat Completions — Audio Understanding (`+"`POST /v1/chat/completions`"+`)
`+"```json"+`
{
  "model": "gpt-6.3-astra",
  "stream": true,
  "messages": [
    {
      "role": "user",
      "content": [
        { "type": "text", "text": "Transcribe and summarize this MP3 audio." },
        { "type": "input_audio", "input_audio": { "data": "<BASE64_MP3>", "format": "mp3" } }
      ]
    }
  ]
}
`+"```"+`

### 3.3 Responses API — Video Frame Understanding (`+"`POST /v1/responses`"+`)
`+"```json"+`
{
  "model": "gpt-6.3-astra",
  "stream": true,
  "input": [
    {
      "role": "user",
      "content": [
        { "type": "input_text", "text": "请按时间顺序描述这段视频的画面变化。" },
        { "type": "video_url", "video_url": { "url": "data:video/mp4;base64,<BASE64_MP4>", "max_frames": 6 } }
      ]
    }
  ]
}
`+"```"+`

### 3.4 Chat Completions — Video Frame Understanding (`+"`POST /v1/chat/completions`"+`)
`+"```json"+`
{
  "model": "gpt-6.3-astra",
  "stream": true,
  "messages": [
    {
      "role": "user",
      "content": [
        { "type": "text", "text": "Describe what happens in this video." },
        { "type": "video_url", "video_url": { "url": "https://example.com/demo.mp4", "max_frames": 6 } }
      ]
    }
  ]
}
`+"```"+`

---

## 4. Image Generation

- **Standard OpenAI Images API**: `+"`POST %s/v1/images/generations`"+` and `+"`POST %s/v1/images/edits`"+`
- **Chat / Responses Bridge**: Calling `+"`POST %s/v1/chat/completions`"+` or `+"`POST %s/v1/responses`"+` with an image model ID automatically routes to image generation and returns Markdown image output.
- **Explicit Resolution**: Pass `+"`size`"+` (e.g. `+"`\"1024x1024\"`"+`, `+"`\"2048x2048\"`"+`) or `+"`imageConfig.imageSize`"+` (`+"`\"1K\"`"+`, `+"`\"2K\"`"+`, `+"`\"4K\"`"+`).

---

## 5. Video Generation — Pricing, Free Pre-Flight Quote & Native Official Protocols

All %d video models are billed **per second by resolution** (`+"`actual_cost_usd = duration_seconds × base_price_per_second_usd × effective_video_multiplier`"+`) and run as async tasks: **1) Verify exact cost (free dry-run) -> 2) Submit task -> 3) Poll status until succeeded -> 4) Download MP4 from `+"`video_url`"+` or `+"`GET /v1/videos/{task_id}/content`"+`**.
You can use **each vendor's official native API format directly** without rewriting payloads — just point Base URL to `+"`%s`"+`!

### 5.0 Video Pricing & Zero-Charge Pre-Flight Cost Estimation (Recommended Before Submitting)
- **Full Key Rate Card (Free)**: `+"`GET %s/v1/videos/pricing`"+` — returns every priced video model, per-second USD rates by resolution, and your key's effective video multiplier.
- **Exact Dry-Run Quote (Free, No Balance Hold)**: `+"`POST %s/v1/videos/estimate`"+` (also `+"`GET %s/v1/videos/estimate?model=seedance-2-5&resolution=480p&duration=8`"+` and `+"`/v1/videos/quote`"+`) — `+"`POST`"+` auto-detects all 7 vendor payload schemas (Runway/OpenAI, Ark `+"`content[]`"+`, DashScope `+"`input/parameters`"+`, Kling `+"`model_name/mode`"+`, MiniMax `+"`1080P`"+`, Google Veo `+"`instances/parameters`"+`, Lightricks LTX `+"`1920x1080`"+`, prompt optional); `+"`GET`"+` supports `+"`model`"+`, `+"`resolution`"+`, `+"`duration`"+`, `+"`ratio`"+`, `+"`mode`"+`, `+"`fps`"+`, `+"`hdr`"+`, and `+"`generate_audio`"+`. Returns exact `+"`estimated_actual_cost_usd`"+` + `+"`formula`"+` with `+"`dry_run: true, billable: false`"+`.
`+"```bash"+`
curl -sS -X POST "%s/v1/videos/estimate" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"seedance-2-5","resolution":"480p","duration":8,"ratio":"16:9"}'
`+"```"+`
- Example response: `+"`{\"dry_run\":true,\"billable\":false,\"model\":\"seedance-2-5\",\"resolution\":\"480p\",\"duration\":8,\"effective_price_per_second_usd\":0.4,\"estimated_actual_cost_usd\":3.2,\"formula\":\"8s * $0.40/s * 1x = $3.20\"}`"+`.

### 5.1 HappyWan / Wan (Alibaba DashScope Official Format)
- **Create**: `+"`POST %s/api/v1/services/aigc/video-generation/video-synthesis`"+` or `+"`POST %s/api/v1/videos/tasks`"+`
- **Poll**: `+"`GET %s/api/v1/tasks/{task_id}`"+` or `+"`GET %s/api/v1/videos/tasks/{task_id}`"+`
`+"```json"+`
{
  "model": "happywan",
  "input": {
    "prompt": "A golden retriever running on a sunny beach, cinematic 4k",
    "img_url": "https://example.com/first-frame.jpg"
  },
  "parameters": {
    "size": "1280*720",
    "resolution": "720p",
    "duration": 5,
    "audio": true
  }
}
`+"```"+`
- Response returns `+"`output.task_id`"+`, `+"`output.task_status`"+` (`+"`PENDING` / `RUNNING` / `SUCCEEDED` / `FAILED`"+`), and `+"`output.video_url`"+`.

### 5.2 Seedance (Volcengine Ark Official Format)
- **Create**: `+"`POST %s/api/v3/contents/generations/tasks`"+`
- **Poll**: `+"`GET %s/api/v3/contents/generations/tasks/{task_id}`"+`
`+"```json"+`
{
  "model": "seedance-2-5",
  "content": [
    { "type": "text", "text": "Cyberpunk neon street at night in rain --rs 720p --rt 16:9 --dur 5" },
    { "type": "image_url", "image_url": { "url": "https://example.com/first.jpg" }, "role": "first_frame" }
  ]
}
`+"```"+`
- Supports `+"`role`"+`: `+"`first_frame`"+`, `+"`last_frame`"+`, `+"`reference_image`"+` and inline CLI flags `+"`--rs`"+`, `+"`--rt`"+`, `+"`--dur`"+`, `+"`--seed`"+`. Response returns `+"`id`"+`, `+"`status`"+`, `+"`content.video_url`"+`.

### 5.3 Kling AI (Official Format)
- **Create**: `+"`POST %s/v1/videos/text2video`"+`, `+"`POST %s/v1/videos/image2video`"+`, `+"`POST %s/v1/videos/multi-image2video`"+`, `+"`POST %s/v1/videos/omni-video`"+`
- **Poll**: `+"`GET %s/v1/videos/text2video/{task_id}`"+` (or matching endpoint)
`+"```json"+`
{
  "model_name": "kling-v4",
  "prompt": "Slow motion ocean waves crashing at sunset",
  "image": "https://example.com/start.jpg",
  "image_tail": "https://example.com/end.jpg",
  "mode": "pro",
  "duration": "5",
  "aspect_ratio": "16:9",
  "sound": "on"
}
`+"```"+`
- Raw Base64 without `+"`data:`"+` prefix is auto-detected. Multi-image references support `+"`<<<image_1>>>`"+` or `+"`@图片1`"+`. Response returns `+"`code: 0`"+`, `+"`data.task_id`"+`, `+"`data.task_status`"+` (`+"`submitted`/`processing`/`succeed`/`failed`"+`), `+"`data.task_result.videos[0].url`"+`.

### 5.4 MiniMax Hailuo (Official Format)
- **Create**: `+"`POST %s/v1/video_generation`"+`
- **Poll**: `+"`GET %s/v1/query/video_generation?task_id={task_id}`"+`
- **Retrieve File URL**: `+"`GET %s/v1/files/retrieve?file_id={file_id}`"+`
`+"```json"+`
{
  "model": "MiniMax-Hailuo-3.0",
  "prompt": "A cinematic drone shot over misty emerald mountains",
  "first_frame_image": "https://example.com/start.jpg",
  "duration": 6,
  "resolution": "768P"
}
`+"```"+`

### 5.5 Google Veo (Official LRO Format)
- **Create**: `+"`POST %s/v1beta/models/veo-3.1-generate-preview:predictLongRunning`"+`
- **Poll**: `+"`GET %s/v1beta/operations/{task_id}`"+`
`+"```json"+`
{
  "instances": [
    { "prompt": "Sunlight filtering through a quiet bamboo forest, 4k realism" }
  ],
  "parameters": {
    "aspectRatio": "16:9",
    "resolution": "720p",
    "durationSeconds": 8,
    "generateAudio": true
  }
}
`+"```"+`

### 5.6 Lightricks LTX (Official Format)
- **Create**: `+"`POST %s/v1/text-to-video`"+` or `+"`POST %s/v1/image-to-video`"+`
- **Poll**: `+"`GET %s/v1/tasks/{task_id}`"+`
`+"```json"+`
{
  "model": "ltx-video-2.5-pro",
  "prompt": "A steam train crossing a snowy viaduct at dawn",
  "resolution": "1920x1080",
  "duration": 6,
  "fps": 24,
  "generate_audio": true
}
`+"```"+`

### 5.7 Unified Runway / OpenAI / xAI Format (Works for All %d Models)
- **Create**: `+"`POST %s/v1/videos`"+` (also `+"`POST /v1/text_to_video`"+`, `+"`POST /v1/image_to_video`"+`)
- **Poll**: `+"`GET %s/v1/videos/{task_id}`"+` (also `+"`GET /v1/tasks/{task_id}`"+`)
- **Direct Binary MP4 Download**: `+"`GET %s/v1/videos/{task_id}/content`"+`
`+"```json"+`
{
  "model": "seedance-2-5",
  "prompt": "A white-haired dancer in a black gown under spotlight, @图片1 facial reference",
  "resolution": "720p",
  "ratio": "16:9",
  "duration": 5,
  "audio": true,
  "reference_images": [
    { "url": "https://example.com/portrait.jpg" }
  ]
}
`+"```"+`

---

## 6. Complete Video Model Catalog (%d Models)

> Public flat rates below reflect active non-exclusive groups (no text or user multiplier stacking). Because different groups may automatically price from their own active pool costs or carry promo overrides, always verify exact per-key cost via `+"`GET /v1/videos/pricing`"+` or `+"`POST /v1/videos/estimate`"+` (both 100%% free).

| Model ID | Provider / Name | Official Aliases | Resolutions | Price (USD/s) | Duration (s) | Ratios | Image / End / Refs | Audio |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- | :---: |
`,
		baseURL, baseURL, baseURL,
		policySection,
		baseURL, baseURL,
		baseURL, baseURL, baseURL, baseURL,
		baseURL, baseURL, baseURL, baseURL,
		len(specs), baseURL,
		baseURL, baseURL, baseURL, baseURL,
		baseURL, baseURL, baseURL, baseURL,
		baseURL, baseURL,
		baseURL, baseURL, baseURL, baseURL, baseURL,
		baseURL, baseURL, baseURL,
		baseURL, baseURL,
		baseURL, baseURL, baseURL,
		len(specs), baseURL, baseURL, baseURL,
		len(specs),
	)

	for _, s := range specs {
		aliases := "-"
		if len(s.Aliases) > 0 {
			maxShow := len(s.Aliases)
			if maxShow > 4 {
				maxShow = 4
			}
			aliases = "`" + strings.Join(s.Aliases[:maxShow], "`, `") + "`"
			if len(s.Aliases) > maxShow {
				aliases += fmt.Sprintf(" (+%d)", len(s.Aliases)-maxShow)
			}
		}

		resStr := strings.Join(s.Resolutions, "/")
		if resStr == "" {
			resStr = s.DefaultResolution
		}

		durStr := formatModelDurationSpec(s)
		ratioStr := strings.Join(s.Ratios, ", ")
		if ratioStr == "" {
			ratioStr = s.DefaultRatio
		}

		var capParts []string
		if s.SupportsTextToVideo {
			capParts = append(capParts, "T2V")
		}
		if s.SupportsImageToVideo {
			capParts = append(capParts, "I2V")
		}
		if s.SupportsEndFrame {
			capParts = append(capParts, "EndFrame")
		}
		if s.MaxImageReferences > 0 {
			capParts = append(capParts, fmt.Sprintf("Refs<=%d", s.MaxImageReferences))
		}
		audioStr := "No"
		if s.SupportsAudio {
			audioStr = "Yes"
		}

		priceStr := "`GET /v1/videos/pricing`"
		if pm := publicPrices[s.ID]; len(pm) > 0 {
			priceParts := make([]string, 0, len(pm))
			for _, res := range s.Resolutions {
				if val, ok := pm[res]; ok && val >= 0 && !math.IsNaN(val) && !math.IsInf(val, 0) {
					priceParts = append(priceParts, fmt.Sprintf("%s: $%s/s", res, formatDocsCompactUSD(val)))
				}
			}
			if len(priceParts) > 0 {
				priceStr = strings.Join(priceParts, ", ")
			}
		}

		fmt.Fprintf(&b, "| `%s` | %s · %s | %s | %s | %s | %s | %s | %s | %s |\n",
			s.ID,
			s.Provider,
			s.DisplayName,
			aliases,
			resStr,
			priceStr,
			durStr,
			ratioStr,
			strings.Join(capParts, ", "),
			audioStr,
		)
	}

	b.WriteString(`
---

## 7. Quick Troubleshooting for Agents

- **HTTP 401 / 403**: Check ` + "`Authorization: Bearer <KEY>`" + ` and verify the model is included in your key's group via ` + "`GET /v1/models`" + `.
- **Video task stays in ` + "`PENDING`/`RUNNING`" + `**: Poll every 5-8 seconds; generation typically takes 40-180 seconds depending on model & resolution.
- **Audio understanding returns ` + "`Audio input is not supported`" + `**: Switch model to ` + "`gpt-6.3-astra`" + `.
- **Images in Kling/DashScope/Seedance**: Public HTTPS URLs and Base64 data URIs are both accepted; raw Base64 strings are automatically wrapped with MIME headers.
`)

	return b.String()
}

func formatModelDurationSpec(s service.RunwayModelSpec) string {
	if len(s.AllowedDurations) > 0 {
		parts := make([]string, 0, len(s.AllowedDurations))
		for _, d := range s.AllowedDurations {
			parts = append(parts, strconv.Itoa(d))
		}
		return strings.Join(parts, "/")
	}
	if s.MinDuration == s.MaxDuration {
		return strconv.Itoa(s.MinDuration)
	}
	return fmt.Sprintf("%d-%d (def %d)", s.MinDuration, s.MaxDuration, s.DefaultDuration)
}
