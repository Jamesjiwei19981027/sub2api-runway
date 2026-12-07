package service

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// RunwayOptionStyle identifies how a Runway web task's `options` object is serialized
// for POST /v1/tasks on api.runwayml.com.
type RunwayOptionStyle string

const (
	RunwayStyleSeedance25     RunwayOptionStyle = "seedance_2_5"
	RunwayStyleSeedance2      RunwayOptionStyle = "seedance_2"
	RunwayStyleKling4         RunwayOptionStyle = "kling_4"
	RunwayStyleKling4Flash    RunwayOptionStyle = "kling_4_flash"
	RunwayStyleKling3Turbo    RunwayOptionStyle = "kling_3_turbo"
	RunwayStyleKling3Pixel    RunwayOptionStyle = "kling_3_pixel"
	RunwayStyleKling26Pro     RunwayOptionStyle = "kling_2_6_pro"
	RunwayStyleKling25Turbo   RunwayOptionStyle = "kling_2_5_turbo"
	RunwayStyleGen45          RunwayOptionStyle = "gen4_5"
	RunwayStyleGen4I2V        RunwayOptionStyle = "gen4_i2v"
	RunwayStyleVeo31          RunwayOptionStyle = "veo3_1"
	RunwayStyleGeminiOmni     RunwayOptionStyle = "gemini_omni"
	RunwayStyleAlibabaRatio   RunwayOptionStyle = "alibaba_ratio"
	RunwayStyleHappyHorse     RunwayOptionStyle = "happyhorse"
	RunwayStyleWan26          RunwayOptionStyle = "wan_2_6"
	RunwayStyleXAIVideo       RunwayOptionStyle = "xai_video"
	RunwayStyleXAIVideo15Lite RunwayOptionStyle = "xai_video_1_5_lite"
	RunwayStyleMinimaxRatio   RunwayOptionStyle = "minimax_ratio"
	RunwayStyleMinimaxMax     RunwayOptionStyle = "minimax_max"
	RunwayStyleLTX25          RunwayOptionStyle = "ltx_2_5"
	RunwayStyleFlux3Video     RunwayOptionStyle = "flux_3_video"
)

// RunwayUploadedAsset represents an image uploaded to Runway's asset storage via /v1/uploads.
type RunwayUploadedAsset struct {
	AssetID string
	URL     string
}

// RunwayModelSpec is the single source of truth for a Runway web video model:
// model IDs, upstream taskType, option serialization, parameter validation, and
// verified credits/second pricing tiers.
type RunwayModelSpec struct {
	ID                   string
	Aliases              []string
	TaskType             string
	I2VTaskType          string // Optional alternate taskType when an image is provided (e.g. kling_2_6_image_to_video).
	DisplayName          string
	TaskNamePrefix       string
	Provider             string
	PriceFamily          string
	Style                RunwayOptionStyle
	SupportsTextToVideo  bool
	SupportsImageToVideo bool
	MaxPromptLength      int
	MinDuration          int
	MaxDuration          int
	AllowedDurations     []int
	DefaultDuration      int
	Resolutions          []string
	DefaultResolution    string
	Ratios               []string
	DefaultRatio         string
	SupportsAudio        bool
	DefaultAudio         bool
	SupportsOutputFormat bool
	OutputFormats        []string
	DefaultOutputFormat  string
	SupportsSeed         bool
	SupportsFPS          bool
	AllowedFPS           []int
	DefaultFPS           int
	SupportsHDR          bool
	OmitWireResolution   bool
	CreditsPerSecond     map[string]float64
}

var (
	seedanceRatios   = []string{"21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}
	kling4Ratios     = []string{"21:9", "16:9", "9:16", "1:1", "adaptive"}
	kling3Ratios     = []string{"16:9", "9:16", "1:1"}
	gen4Ratios       = []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"}
	veoRatios        = []string{"16:9", "9:16"}
	geminiOmniRatios = []string{"auto", "16:9", "9:16"}
	happywanRatios   = []string{"adaptive", "21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}
	wan3Ratios       = []string{"adaptive", "16:9", "4:3", "1:1", "3:4", "9:16"}
	happyHorseRatios = []string{"16:9", "9:16", "1:1", "4:3", "3:4"}
	xaiVideoRatios   = []string{"16:9", "9:16", "1:1", "4:3", "3:4", "3:2", "2:3"}
	flux3Ratios      = []string{"auto", "21:9", "2:1", "16:9", "4:3", "1:1", "3:4", "9:16"}
	ltxFPSValues     = []int{24, 25, 48, 50}
)

var runwayModelCatalog = []RunwayModelSpec{
	// ── ByteDance Seedance ───────────────────────────────────────────────────
	{
		ID: RunwayModelSeedance25, Aliases: []string{"seedance_2_5", "seedance-2.5", "sd2.5"},
		TaskType: "seedance_2_5", DisplayName: "Seedance 2.5", TaskNamePrefix: "Seedance 2_5",
		Provider: "ByteDance", PriceFamily: VideoPriceFamilyRunwaySeedance25, Style: RunwayStyleSeedance25,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 15000,
		MinDuration: 4, MaxDuration: 30, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p", "1080p", "4k"}, DefaultResolution: "720p",
		Ratios: seedanceRatios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		SupportsOutputFormat: true, OutputFormats: []string{"mp4", "mov"}, DefaultOutputFormat: "mov",
		SupportsSeed:     true,
		CreditsPerSecond: map[string]float64{"480p": 20, "720p": 30, "1080p": 68, "4k": 110},
	},
	{
		ID: RunwayModelSeedance25Flash, Aliases: []string{"seedance_2_5_flash", "seedance-2.5-flash"},
		TaskType: "seedance_2_5_flash", DisplayName: "Seedance 2.5 Flash", TaskNamePrefix: "Seedance 2_5 Flash",
		Provider: "ByteDance", PriceFamily: VideoPriceFamilyRunwaySeedance25Flash, Style: RunwayStyleSeedance25,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 15000,
		MinDuration: 4, MaxDuration: 30, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p"}, DefaultResolution: "720p",
		Ratios: seedanceRatios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		SupportsOutputFormat: true, OutputFormats: []string{"mp4", "mov"}, DefaultOutputFormat: "mov",
		SupportsSeed:     true,
		CreditsPerSecond: map[string]float64{"480p": 13, "720p": 20},
	},
	{
		ID: RunwayModelSeedance2, Aliases: []string{"seedance_2", "seedance-2.0", "seedance-2-0"},
		TaskType: "seedance_2", DisplayName: "Seedance 2.0", TaskNamePrefix: "Seedance 2_0",
		Provider: "ByteDance", PriceFamily: VideoPriceFamilyRunwaySeedance2, Style: RunwayStyleSeedance2,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 10000,
		MinDuration: 4, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p", "1080p", "4k"}, DefaultResolution: "720p",
		Ratios: seedanceRatios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true, SupportsSeed: true,
		CreditsPerSecond: map[string]float64{"480p": 14, "720p": 30, "1080p": 40, "4k": 150},
	},
	{
		ID: RunwayModelSeedance2Fast, Aliases: []string{"seedance_2_fast", "seedance-2.0-fast"},
		TaskType: "seedance_2_fast", DisplayName: "Seedance 2.0 Fast", TaskNamePrefix: "Seedance 2_0 Fast",
		Provider: "ByteDance", PriceFamily: VideoPriceFamilyRunwaySeedance2Fast, Style: RunwayStyleSeedance2,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 10000,
		MinDuration: 4, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p"}, DefaultResolution: "720p",
		Ratios: seedanceRatios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true, SupportsSeed: true,
		CreditsPerSecond: map[string]float64{"480p": 11, "720p": 24},
	},
	{
		ID: RunwayModelSeedance2Mini, Aliases: []string{"seedance_2_mini", "seedance-2.0-mini"},
		TaskType: "seedance_2_mini", DisplayName: "Seedance 2.0 Mini", TaskNamePrefix: "Seedance 2_0 Mini",
		Provider: "ByteDance", PriceFamily: VideoPriceFamilyRunwaySeedance2Mini, Style: RunwayStyleSeedance2,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 10000,
		MinDuration: 4, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p"}, DefaultResolution: "720p",
		Ratios: seedanceRatios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true, SupportsSeed: true,
		CreditsPerSecond: map[string]float64{"480p": 7, "720p": 15},
	},

	// ── Kling ────────────────────────────────────────────────────────────────
	{
		ID: RunwayModelKling4, Aliases: []string{"kling-4", "kling-4.0", "kling_4_0", RunwayModelKling},
		TaskType: "kling_4", DisplayName: "Kling 4.0", TaskNamePrefix: "Kling 4_0",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKling4, Style: RunwayStyleKling4,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 26000,
		MinDuration: 3, MaxDuration: 30, DefaultDuration: 3,
		Resolutions: []string{"720p", "1080p", "4k"}, DefaultResolution: "720p",
		Ratios: kling4Ratios, DefaultRatio: "16:9",
		SupportsHDR:      true,
		CreditsPerSecond: map[string]float64{"720p": 15.8, "1080p": 23.6, "4k": 55},
	},
	{
		ID: RunwayModelKling4Flash, Aliases: []string{"kling-4-flash", "kling-4.0-flash"},
		TaskType: "kling_4_flash", DisplayName: "Kling 4.0 Flash", TaskNamePrefix: "Kling 4_0 Flash",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKling4Flash, Style: RunwayStyleKling4Flash,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 26000,
		MinDuration: 3, MaxDuration: 20, DefaultDuration: 5,
		Resolutions: []string{"720p"}, DefaultResolution: "720p",
		Ratios:           kling4Ratios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"720p": 9.4},
	},
	{
		ID: RunwayModelKling30Turbo, Aliases: []string{"kling-3.0-turbo", "kling-3-0-turbo"},
		TaskType: "kling_3_0_turbo", DisplayName: "Kling 3.0 Turbo", TaskNamePrefix: "Kling 3_0 Turbo",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKling30Turbo, Style: RunwayStyleKling3Turbo,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 3, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"720p", "1080p"}, DefaultResolution: "720p",
		Ratios:           kling3Ratios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"720p": 14, "1080p": 16},
	},
	{
		ID: RunwayModelKling30Standard, Aliases: []string{"kling-3.0-standard", "kling-3-0-standard"},
		TaskType: "kling_3_0_standard", DisplayName: "Kling 3.0 Standard", TaskNamePrefix: "Kling 3_0 Standard",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKling30Standard, Style: RunwayStyleKling3Pixel,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 3, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"720p"}, DefaultResolution: "720p",
		Ratios:           kling3Ratios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"720p": 13},
	},
	{
		ID: RunwayModelKling30Pro, Aliases: []string{"kling-3.0-pro", "kling-3-0-pro"},
		TaskType: "kling_3_0_pro", DisplayName: "Kling 3.0 Pro", TaskNamePrefix: "Kling 3_0 Pro",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKling30Pro, Style: RunwayStyleKling3Pixel,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 3, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"1080p"}, DefaultResolution: "1080p",
		Ratios:           kling3Ratios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"1080p": 17},
	},
	{
		ID: RunwayModelKling304K, Aliases: []string{"kling-3.0-4k", "kling-3-0-4k"},
		TaskType: "kling_3_0_4k", DisplayName: "Kling 3.0 4K", TaskNamePrefix: "Kling 3_0 4K",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKling304K, Style: RunwayStyleKling3Pixel,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 3, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"4k"}, DefaultResolution: "4k",
		Ratios:           kling3Ratios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"4k": 43},
	},
	{
		ID: RunwayModelKlingO3Standard, Aliases: []string{"kling-o3-standard"},
		TaskType: "kling_o3_standard", DisplayName: "Kling O3 Standard", TaskNamePrefix: "Kling O3 Standard",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKlingO3Standard, Style: RunwayStyleKling3Pixel,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 3, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"720p"}, DefaultResolution: "720p",
		Ratios:           kling3Ratios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"720p": 13},
	},
	{
		ID: RunwayModelKlingO3Pro, Aliases: []string{"kling-o3-pro"},
		TaskType: "kling_o3_pro", DisplayName: "Kling O3 Pro", TaskNamePrefix: "Kling O3 Pro",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKlingO3Pro, Style: RunwayStyleKling3Pixel,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 3, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"1080p"}, DefaultResolution: "1080p",
		Ratios:           kling3Ratios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"1080p": 17},
	},
	{
		ID: RunwayModelKlingO34K, Aliases: []string{"kling-o3-4k"},
		TaskType: "kling_o3_4k", DisplayName: "Kling O3 4K", TaskNamePrefix: "Kling O3 4K",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKlingO34K, Style: RunwayStyleKling3Pixel,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 3, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"4k"}, DefaultResolution: "4k",
		Ratios:           kling3Ratios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"4k": 43},
	},
	{
		ID: RunwayModelKling26Pro, Aliases: []string{"kling-2.6-pro", "kling-2-6-pro", "kling_2_6_image_to_video"},
		TaskType: "kling_2_6_pro", I2VTaskType: "kling_2_6_image_to_video",
		DisplayName: "Kling 2.6 Pro", TaskNamePrefix: "Kling 2_6 Pro",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKling26Pro, Style: RunwayStyleKling26Pro,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 5, MaxDuration: 10, AllowedDurations: []int{5, 10}, DefaultDuration: 5,
		Resolutions: []string{"1080p"}, DefaultResolution: "1080p",
		Ratios: kling3Ratios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		CreditsPerSecond: map[string]float64{"1080p": 25},
	},
	{
		ID: RunwayModelKling25TurboPro, Aliases: []string{"kling-2.5-turbo-pro", "kling-2-5-turbo-pro"},
		TaskType: "kling_2_5_turbo_pro", DisplayName: "Kling 2.5 Turbo Pro", TaskNamePrefix: "Kling 2_5 Turbo Pro",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKling25TurboPro, Style: RunwayStyleKling25Turbo,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 5, MaxDuration: 10, AllowedDurations: []int{5, 10}, DefaultDuration: 5,
		Resolutions: []string{"720p"}, DefaultResolution: "720p",
		Ratios:           kling3Ratios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"720p": 12},
	},
	{
		ID: RunwayModelKling25TurboStandard, Aliases: []string{"kling-2.5-turbo", "kling-2-5-turbo-standard"},
		TaskType: "kling_2_5_turbo_standard", DisplayName: "Kling 2.5 Turbo (I2V)", TaskNamePrefix: "Kling 2_5 Turbo",
		Provider: "Kling", PriceFamily: VideoPriceFamilyRunwayKling25TurboStandard, Style: RunwayStyleKling25Turbo,
		SupportsTextToVideo: false, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 5, MaxDuration: 10, AllowedDurations: []int{5, 10}, DefaultDuration: 5,
		Resolutions: []string{"720p"}, DefaultResolution: "720p",
		Ratios:           kling3Ratios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"720p": 10},
	},

	// ── Runway Native ────────────────────────────────────────────────────────
	{
		ID: RunwayModelGen45, Aliases: []string{"gen-4.5", "gen-4-5", "gen4_5"},
		TaskType: "gen4.5", DisplayName: "Gen-4.5", TaskNamePrefix: "Gen-4_5",
		Provider: "Runway", PriceFamily: VideoPriceFamilyRunwayGen45, Style: RunwayStyleGen45,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 5000,
		MinDuration: 2, MaxDuration: 10, DefaultDuration: 5,
		Resolutions: []string{"720p", "1080p"}, DefaultResolution: "720p",
		Ratios: gen4Ratios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: false,
		SupportsSeed: true, SupportsFPS: true, AllowedFPS: []int{24, 25}, DefaultFPS: 24,
		CreditsPerSecond: map[string]float64{"720p": 12, "1080p": 12},
	},
	{
		ID: RunwayModelGen4, Aliases: []string{"gen-4"},
		TaskType: "gen4", DisplayName: "Gen-4 (I2V)", TaskNamePrefix: "Gen-4",
		Provider: "Runway", PriceFamily: VideoPriceFamilyRunwayGen4, Style: RunwayStyleGen4I2V,
		SupportsTextToVideo: false, SupportsImageToVideo: true, MaxPromptLength: 1000,
		MinDuration: 2, MaxDuration: 10, AllowedDurations: []int{5, 10}, DefaultDuration: 5,
		Resolutions: []string{"720p", "1080p"}, DefaultResolution: "720p",
		Ratios: gen4Ratios, DefaultRatio: "16:9",
		SupportsSeed:     true,
		CreditsPerSecond: map[string]float64{"720p": 12, "1080p": 12},
	},
	{
		ID: RunwayModelGen4Turbo, Aliases: []string{"gen-4-turbo", "gen4-turbo"},
		TaskType: "gen4_turbo", DisplayName: "Gen-4 Turbo (I2V)", TaskNamePrefix: "Gen-4 Turbo",
		Provider: "Runway", PriceFamily: VideoPriceFamilyRunwayGen4Turbo, Style: RunwayStyleGen4I2V,
		SupportsTextToVideo: false, SupportsImageToVideo: true, MaxPromptLength: 1000,
		MinDuration: 2, MaxDuration: 10, AllowedDurations: []int{5, 10}, DefaultDuration: 5,
		Resolutions: []string{"720p", "1080p"}, DefaultResolution: "720p",
		Ratios: gen4Ratios, DefaultRatio: "16:9",
		SupportsSeed:     true,
		CreditsPerSecond: map[string]float64{"720p": 5, "1080p": 5},
	},

	// ── Google ───────────────────────────────────────────────────────────────
	{
		ID: RunwayModelVeo31, Aliases: []string{"veo-3.1", "veo-3-1", "veo3.1", RunwayModelVeo},
		TaskType: "veo3_1", DisplayName: "Veo 3.1", TaskNamePrefix: "Veo 3_1",
		Provider: "Google", PriceFamily: VideoPriceFamilyRunwayVeo31, Style: RunwayStyleVeo31,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 5000,
		MinDuration: 4, MaxDuration: 8, AllowedDurations: []int{4, 6, 8}, DefaultDuration: 6,
		Resolutions: []string{"720p", "1080p"}, DefaultResolution: "720p",
		Ratios: veoRatios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		CreditsPerSecond: map[string]float64{"720p": 40, "1080p": 40},
	},
	{
		ID: RunwayModelGeminiOmni12Flash, Aliases: []string{"gemini-omni-1.2-flash", "gemini-omni-1-2-flash"},
		TaskType: "gemini_omni_1_2_flash", DisplayName: "Gemini Omni 1.2 Flash", TaskNamePrefix: "Gemini Omni 1_2 Flash",
		Provider: "Google", PriceFamily: VideoPriceFamilyRunwayGeminiOmni12Flash, Style: RunwayStyleGeminiOmni,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 4000,
		MinDuration: 3, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"360p", "720p", "1080p", "4k"}, DefaultResolution: "720p",
		Ratios:           geminiOmniRatios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"360p": 2, "720p": 7, "1080p": 10, "4k": 21},
	},
	{
		ID: RunwayModelGeminiOmni11Flash, Aliases: []string{"gemini-omni-1.1-flash", "gemini-omni-1-1-flash"},
		TaskType: "gemini_omni_1_1_flash", DisplayName: "Gemini Omni 1.1 Flash", TaskNamePrefix: "Gemini Omni 1_1 Flash",
		Provider: "Google", PriceFamily: VideoPriceFamilyRunwayGeminiOmni11Flash, Style: RunwayStyleGeminiOmni,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 4000,
		MinDuration: 3, MaxDuration: 10, DefaultDuration: 5,
		Resolutions: []string{"360p", "720p", "1080p", "4k"}, DefaultResolution: "720p",
		Ratios:           geminiOmniRatios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"360p": 3.4, "720p": 10, "1080p": 15, "4k": 30},
	},
	{
		ID: RunwayModelGeminiOmniFlash, Aliases: []string{"gemini-omni-flash"},
		TaskType: "gemini_omni_flash", DisplayName: "Gemini Omni Flash", TaskNamePrefix: "Gemini Omni Flash",
		Provider: "Google", PriceFamily: VideoPriceFamilyRunwayGeminiOmniFlash, Style: RunwayStyleGeminiOmni,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 4000,
		MinDuration: 3, MaxDuration: 10, DefaultDuration: 5,
		Resolutions: []string{"720p"}, DefaultResolution: "720p",
		Ratios: geminiOmniRatios, DefaultRatio: "16:9",
		OmitWireResolution: true,
		CreditsPerSecond:   map[string]float64{"720p": 10},
	},

	// ── Alibaba ──────────────────────────────────────────────────────────────
	{
		ID: RunwayModelHappyWan, Aliases: []string{"happy-wan"},
		TaskType: "happywan", DisplayName: "HappyWan", TaskNamePrefix: "HappyWan",
		Provider: "Alibaba", PriceFamily: VideoPriceFamilyRunwayHappyWan, Style: RunwayStyleAlibabaRatio,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 25000,
		MinDuration: 2, MaxDuration: 45, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p", "1080p"}, DefaultResolution: "720p",
		Ratios: happywanRatios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		CreditsPerSecond: map[string]float64{"480p": 5, "720p": 10, "1080p": 20},
	},
	{
		ID: RunwayModelHappyWanPrime, Aliases: []string{"happywan-prime", "happy-wan-prime"},
		TaskType: "happywan_prime", DisplayName: "HappyWan Prime", TaskNamePrefix: "HappyWan Prime",
		Provider: "Alibaba", PriceFamily: VideoPriceFamilyRunwayHappyWanPrime, Style: RunwayStyleAlibabaRatio,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 25000,
		MinDuration: 2, MaxDuration: 45, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p", "1080p"}, DefaultResolution: "720p",
		Ratios: happywanRatios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		CreditsPerSecond: map[string]float64{"480p": 6.8, "720p": 14, "1080p": 28},
	},
	{
		ID: RunwayModelWan30, Aliases: []string{"wan-3.0", "wan-3-0"},
		TaskType: "wan_3_0", DisplayName: "Wan 3.0", TaskNamePrefix: "Wan 3_0",
		Provider: "Alibaba", PriceFamily: VideoPriceFamilyRunwayWan30, Style: RunwayStyleAlibabaRatio,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 20000,
		MinDuration: 2, MaxDuration: 30, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p", "1080p"}, DefaultResolution: "720p",
		Ratios: wan3Ratios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		CreditsPerSecond: map[string]float64{"480p": 5, "720p": 10, "1080p": 20},
	},
	{
		ID: RunwayModelWan30Prime, Aliases: []string{"wan-3.0-prime", "wan-3-0-prime"},
		TaskType: "wan_3_0_prime", DisplayName: "Wan 3.0 Prime", TaskNamePrefix: "Wan 3_0 Prime",
		Provider: "Alibaba", PriceFamily: VideoPriceFamilyRunwayWan30Prime, Style: RunwayStyleAlibabaRatio,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 20000,
		MinDuration: 2, MaxDuration: 30, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p", "1080p"}, DefaultResolution: "720p",
		Ratios: wan3Ratios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		CreditsPerSecond: map[string]float64{"480p": 6.8, "720p": 14, "1080p": 28},
	},
	{
		ID: RunwayModelHappyHorse10, Aliases: []string{"happyhorse-1.0", "happyhorse-1-0"},
		TaskType: "happyhorse_1_0", DisplayName: "HappyHorse 1.0", TaskNamePrefix: "HappyHorse 1_0",
		Provider: "Alibaba", PriceFamily: VideoPriceFamilyRunwayHappyHorse10, Style: RunwayStyleHappyHorse,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 3, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"720p", "1080p"}, DefaultResolution: "720p",
		Ratios:           happyHorseRatios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"720p": 15, "1080p": 30},
	},
	{
		ID: RunwayModelWan26, Aliases: []string{"wan-2.6", "wan-2-6"},
		TaskType: "wan_2_6", DisplayName: "Wan 2.6", TaskNamePrefix: "Wan 2_6",
		Provider: "Alibaba", PriceFamily: VideoPriceFamilyRunwayWan26, Style: RunwayStyleWan26,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 1500,
		MinDuration: 5, MaxDuration: 15, AllowedDurations: []int{5, 10, 15}, DefaultDuration: 5,
		Resolutions: []string{"720p", "1080p"}, DefaultResolution: "720p",
		Ratios: kling3Ratios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		CreditsPerSecond: map[string]float64{"720p": 10, "1080p": 15},
	},
	{
		ID: RunwayModelWan26Flash, Aliases: []string{"wan-2.6-flash", "wan-2-6-flash"},
		TaskType: "wan_2_6_flash", DisplayName: "Wan 2.6 Flash (I2V)", TaskNamePrefix: "Wan 2_6 Flash",
		Provider: "Alibaba", PriceFamily: VideoPriceFamilyRunwayWan26Flash, Style: RunwayStyleWan26,
		SupportsTextToVideo: false, SupportsImageToVideo: true, MaxPromptLength: 1500,
		MinDuration: 5, MaxDuration: 15, AllowedDurations: []int{5, 10, 15}, DefaultDuration: 5,
		Resolutions: []string{"720p", "1080p"}, DefaultResolution: "720p",
		Ratios: kling3Ratios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		CreditsPerSecond: map[string]float64{"720p": 5, "1080p": 10},
	},

	// ── xAI ──────────────────────────────────────────────────────────────────
	{
		ID: RunwayModelXAIVideo15, Aliases: []string{"xai-video-1.5", "runway-grok-imagine-1.5"},
		TaskType: "xai_video_generation_1_5", DisplayName: "Grok Imagine 1.5", TaskNamePrefix: "Grok Imagine 1_5",
		Provider: "xAI", PriceFamily: VideoPriceFamilyRunwayXAIVideo15, Style: RunwayStyleXAIVideo,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 2, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p", "1080p"}, DefaultResolution: "720p",
		Ratios:           xaiVideoRatios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"480p": 10, "720p": 16, "1080p": 29},
	},
	{
		ID: RunwayModelXAIVideo15Lite, Aliases: []string{"xai-video-1.5-lite", "runway-grok-imagine-1.5-lite"},
		TaskType: "xai_video_generation_1_5_lite", DisplayName: "Grok Imagine 1.5 Lite", TaskNamePrefix: "Grok Imagine 1_5 Lite",
		Provider: "xAI", PriceFamily: VideoPriceFamilyRunwayXAIVideo15Lite, Style: RunwayStyleXAIVideo15Lite,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 1, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p", "1080p"}, DefaultResolution: "720p",
		Ratios:           xaiVideoRatios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"480p": 2, "720p": 3, "1080p": 14},
	},
	{
		ID: RunwayModelXAIVideo, Aliases: []string{"xai-video", "runway-grok-imagine"},
		TaskType: "xai_video_generation", DisplayName: "Grok Imagine", TaskNamePrefix: "Grok Imagine",
		Provider: "xAI", PriceFamily: VideoPriceFamilyRunwayXAIVideo, Style: RunwayStyleXAIVideo,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 2500,
		MinDuration: 1, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"480p", "720p"}, DefaultResolution: "720p",
		Ratios:           xaiVideoRatios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"480p": 6, "720p": 8},
	},

	// ── MiniMax ──────────────────────────────────────────────────────────────
	{
		ID: RunwayModelMinimaxH3, Aliases: []string{"minimax-h3", "minimax-hailuo-3-0"},
		TaskType: "minimax_hailuo_3_0", DisplayName: "MiniMax H3", TaskNamePrefix: "MiniMax H3",
		Provider: "MiniMax", PriceFamily: VideoPriceFamilyRunwayMinimaxH3, Style: RunwayStyleMinimaxRatio,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 6000,
		MinDuration: 5, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"768p", "2k"}, DefaultResolution: "768p",
		Ratios:           happywanRatios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"768p": 10, "2k": 15},
	},
	{
		ID: RunwayModelMinimaxH3Highspeed, Aliases: []string{"minimax-h3-highspeed"},
		TaskType: "minimax_h3_highspeed", DisplayName: "MiniMax H3 Highspeed", TaskNamePrefix: "MiniMax H3 Highspeed",
		Provider: "MiniMax", PriceFamily: VideoPriceFamilyRunwayMinimaxH3Highspeed, Style: RunwayStyleMinimaxRatio,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 7000,
		MinDuration: 4, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"480p", "768p"}, DefaultResolution: "768p",
		Ratios:           happywanRatios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"480p": 4, "768p": 6},
	},
	{
		ID: RunwayModelMinimaxH3Lite, Aliases: []string{"minimax-h3-lite"},
		TaskType: "minimax_h3_lite", DisplayName: "MiniMax H3 Lite", TaskNamePrefix: "MiniMax H3 Lite",
		Provider: "MiniMax", PriceFamily: VideoPriceFamilyRunwayMinimaxH3Lite, Style: RunwayStyleMinimaxRatio,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 7000,
		MinDuration: 4, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"480p", "768p"}, DefaultResolution: "768p",
		Ratios:           seedanceRatios, DefaultRatio: "16:9",
		CreditsPerSecond: map[string]float64{"480p": 3, "768p": 4},
	},
	{
		ID: RunwayModelMinimaxH3Max, Aliases: []string{"minimax-h3-max"},
		TaskType: "minimax_h3_max", DisplayName: "MiniMax H3 Max", TaskNamePrefix: "MiniMax H3 Max",
		Provider: "MiniMax", PriceFamily: VideoPriceFamilyRunwayMinimaxH3Max, Style: RunwayStyleMinimaxMax,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 6000,
		MinDuration: 5, MaxDuration: 15, DefaultDuration: 5,
		Resolutions: []string{"480p", "768p"}, DefaultResolution: "768p",
		Ratios: []string{"16:9"}, DefaultRatio: "16:9",
		SupportsSeed:     true,
		CreditsPerSecond: map[string]float64{"480p": 5, "768p": 8},
	},

	// ── Lightricks LTX ───────────────────────────────────────────────────────
	{
		ID: RunwayModelLTX25Pro, Aliases: []string{"ltx-2.5-pro", "ltx-2-5-pro"},
		TaskType: "ltx_2_5_pro", DisplayName: "LTX-2.5 Pro", TaskNamePrefix: "LTX-2_5 Pro",
		Provider: "Lightricks", PriceFamily: VideoPriceFamilyRunwayLTX25Pro, Style: RunwayStyleLTX25,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 5000,
		MinDuration: 6, MaxDuration: 10, AllowedDurations: []int{6, 8, 10}, DefaultDuration: 6,
		Resolutions: []string{"720p", "1080p"}, DefaultResolution: "720p",
		Ratios: veoRatios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		SupportsFPS: true, AllowedFPS: ltxFPSValues, DefaultFPS: 24,
		CreditsPerSecond: map[string]float64{"720p": 12, "1080p": 17},
	},
	{
		ID: RunwayModelLTX25Fast, Aliases: []string{"ltx-2.5-fast", "ltx-2-5-fast"},
		TaskType: "ltx_2_5_fast", DisplayName: "LTX-2.5 Fast", TaskNamePrefix: "LTX-2_5 Fast",
		Provider: "Lightricks", PriceFamily: VideoPriceFamilyRunwayLTX25Fast, Style: RunwayStyleLTX25,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 5000,
		MinDuration: 6, MaxDuration: 20, AllowedDurations: []int{6, 8, 10, 12, 14, 16, 18, 20}, DefaultDuration: 6,
		Resolutions: []string{"720p", "1080p", "1440p", "4k"}, DefaultResolution: "720p",
		Ratios: veoRatios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		SupportsFPS: true, AllowedFPS: ltxFPSValues, DefaultFPS: 24,
		CreditsPerSecond: map[string]float64{"720p": 9, "1080p": 13, "1440p": 19, "4k": 30},
	},

	// ── Black Forest Labs ────────────────────────────────────────────────────
	{
		ID: RunwayModelFlux3Video, Aliases: []string{"flux-3-video", "flux-3"},
		TaskType: "flux_3_video", DisplayName: "FLUX 3 Video", TaskNamePrefix: "FLUX 3 Video",
		Provider: "Black Forest Labs", PriceFamily: VideoPriceFamilyRunwayFlux3Video, Style: RunwayStyleFlux3Video,
		SupportsTextToVideo: true, SupportsImageToVideo: true, MaxPromptLength: 5000,
		MinDuration: 5, MaxDuration: 20, DefaultDuration: 5,
		Resolutions: []string{"720p", "1080p", "2k", "4k"}, DefaultResolution: "720p",
		Ratios: flux3Ratios, DefaultRatio: "16:9",
		SupportsAudio: true, DefaultAudio: true,
		CreditsPerSecond: map[string]float64{"720p": 17, "1080p": 29, "2k": 28, "4k": 41},
	},
}

var (
	runwayModelByLookup   = map[string]RunwayModelSpec{}
	runwayModelByTaskType = map[string]RunwayModelSpec{}
	runwayModelByFamily   = map[string]RunwayModelSpec{}
)

func init() {
	for _, spec := range runwayModelCatalog {
		runwayModelByLookup[strings.ToLower(spec.ID)] = spec
		runwayModelByLookup[strings.ToLower(spec.TaskType)] = spec
		runwayModelByLookup[strings.ToLower(spec.PriceFamily)] = spec
		runwayModelByTaskType[strings.ToLower(spec.TaskType)] = spec
		if spec.I2VTaskType != "" {
			runwayModelByLookup[strings.ToLower(spec.I2VTaskType)] = spec
			runwayModelByTaskType[strings.ToLower(spec.I2VTaskType)] = spec
		}
		runwayModelByFamily[strings.ToLower(spec.PriceFamily)] = spec
		for _, alias := range spec.Aliases {
			runwayModelByLookup[strings.ToLower(alias)] = spec
		}
	}
}

// AllRunwayModelSpecs returns a copy of all registered Runway video model specs in display order.
func AllRunwayModelSpecs() []RunwayModelSpec {
	out := make([]RunwayModelSpec, len(runwayModelCatalog))
	copy(out, runwayModelCatalog)
	return out
}

// DefaultRunwayModelIDs returns all registered Runway video model IDs in display order.
func DefaultRunwayModelIDs() []string {
	ids := make([]string, 0, len(runwayModelCatalog))
	for _, spec := range runwayModelCatalog {
		ids = append(ids, spec.ID)
	}
	return ids
}

// LookupRunwayModelSpec resolves a model ID, alias, upstream taskType, or price family.
func LookupRunwayModelSpec(model string) (RunwayModelSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(model))
	if key == "" {
		return RunwayModelSpec{}, false
	}
	spec, ok := runwayModelByLookup[key]
	return spec, ok
}

// LookupRunwayModelByTaskType resolves an upstream Runway taskType string to its model spec.
func LookupRunwayModelByTaskType(taskType string) (RunwayModelSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(taskType))
	if key == "" {
		return RunwayModelSpec{}, false
	}
	spec, ok := runwayModelByTaskType[key]
	return spec, ok
}

// LookupRunwayModelByPriceFamily resolves a canonical `runway-*` video price family key.
func LookupRunwayModelByPriceFamily(family string) (RunwayModelSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(family))
	if key == "" {
		return RunwayModelSpec{}, false
	}
	spec, ok := runwayModelByFamily[key]
	return spec, ok
}

// CanonicalRunwayModelID returns the canonical public model ID, or "" if unknown.
func CanonicalRunwayModelID(model string) string {
	if spec, ok := LookupRunwayModelSpec(model); ok {
		return spec.ID
	}
	return ""
}

// IsRunwayVideoModel reports whether model is a registered Runway video model (or alias).
func IsRunwayVideoModel(model string) bool {
	_, ok := LookupRunwayModelSpec(model)
	return ok
}

// IsRunwayTextToVideoModel reports whether model supports text-to-video on Runway.
func IsRunwayTextToVideoModel(model string) bool {
	spec, ok := LookupRunwayModelSpec(model)
	return ok && spec.SupportsTextToVideo
}

// NormalizeRunwayResolutionToken canonicalizes a resolution token for Runway models.
func NormalizeRunwayResolutionToken(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "360", "360p":
		return "360p"
	case "480", "480p", "sd":
		return "480p"
	case "720", "720p", "hd":
		return "720p"
	case "768", "768p":
		return "768p"
	case "1080", "1080p", "full_hd", "full-hd", "fhd":
		return "1080p"
	case "1440", "1440p", "qhd":
		return "1440p"
	case "2k":
		return "2k"
	case "4k", "2160", "2160p", "uhd":
		return "4k"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// NormalizeRunwayResolution validates and normalizes resolution against a specific RunwayModelSpec.
func NormalizeRunwayResolution(spec RunwayModelSpec, raw string) (string, bool) {
	norm := NormalizeRunwayResolutionToken(raw)
	if norm == "" {
		return spec.DefaultResolution, true
	}
	if slices.Contains(spec.Resolutions, norm) {
		return norm, true
	}
	return "", false
}

// NormalizeRunwayRatio normalizes an aspect ratio token against a RunwayModelSpec.
func NormalizeRunwayRatio(spec RunwayModelSpec, raw string) (string, bool) {
	r := strings.ToLower(strings.TrimSpace(raw))
	if r == "" {
		return spec.DefaultRatio, true
	}
	if r == "auto" && slices.Contains(spec.Ratios, "adaptive") {
		return "adaptive", true
	}
	if r == "adaptive" && slices.Contains(spec.Ratios, "auto") {
		return "auto", true
	}
	if slices.Contains(spec.Ratios, r) {
		return r, true
	}
	return "", false
}

// RunwayCreditsForSpec computes rounded integer credits for a model spec, duration, and resolution.
func RunwayCreditsForSpec(spec RunwayModelSpec, durationSeconds int, resolution string) int {
	if durationSeconds < spec.MinDuration || durationSeconds > spec.MaxDuration {
		return -1
	}
	res, ok := NormalizeRunwayResolution(spec, resolution)
	if !ok {
		return -1
	}
	rate, ok := spec.CreditsPerSecond[res]
	if !ok || rate <= 0 {
		return -1
	}
	return int(math.Round(rate * float64(durationSeconds)))
}

// ValidateRunwayCreateRequest validates and normalizes req in place against its RunwayModelSpec.
func ValidateRunwayCreateRequest(req *RunwayCreateRequest) (RunwayModelSpec, error) {
	spec, ok := LookupRunwayModelSpec(req.Model)
	if !ok {
		return RunwayModelSpec{}, fmt.Errorf("unsupported runway model: %s", req.Model)
	}
	req.Model = spec.ID

	if spec.MaxPromptLength > 0 && utf8.RuneCountInString(req.Prompt) > spec.MaxPromptLength {
		return RunwayModelSpec{}, fmt.Errorf("%s prompt must be at most %d characters", spec.DisplayName, spec.MaxPromptLength)
	}

	res, ok := NormalizeRunwayResolution(spec, req.Resolution)
	if !ok {
		return RunwayModelSpec{}, fmt.Errorf("%s resolution must be one of %s", spec.DisplayName, strings.Join(spec.Resolutions, ", "))
	}
	req.Resolution = res

	ratio, ok := NormalizeRunwayRatio(spec, req.Ratio)
	if !ok {
		return RunwayModelSpec{}, fmt.Errorf("%s ratio must be one of %s", spec.DisplayName, strings.Join(spec.Ratios, ", "))
	}
	req.Ratio = ratio

	if req.DurationSeconds == 0 {
		if spec.ID == RunwayModelVeo31 && req.Resolution == "1080p" {
			req.DurationSeconds = 8
		} else {
			req.DurationSeconds = spec.DefaultDuration
		}
	}
	if len(spec.AllowedDurations) > 0 {
		// Allow gen4/gen4_turbo legacy 2..10s parse if needed by unit tests; enforce exact set for others.
		if !slices.Contains(spec.AllowedDurations, req.DurationSeconds) {
			return RunwayModelSpec{}, fmt.Errorf("%s duration must be one of %v seconds", spec.DisplayName, spec.AllowedDurations)
		}
	} else if req.DurationSeconds < spec.MinDuration || req.DurationSeconds > spec.MaxDuration {
		return RunwayModelSpec{}, fmt.Errorf("%s duration must be between %d and %d seconds", spec.DisplayName, spec.MinDuration, spec.MaxDuration)
	}

	// Model-specific cross-field constraints verified against Runway's Zod schemas.
	switch spec.ID {
	case RunwayModelVeo31:
		if req.Resolution == "1080p" && req.DurationSeconds != 8 {
			return RunwayModelSpec{}, fmt.Errorf("Veo 3.1 1080p requires duration of 8 seconds")
		}
	case RunwayModelKling4:
		if req.HDR != nil && *req.HDR && req.Resolution == "720p" {
			return RunwayModelSpec{}, fmt.Errorf("Kling 4.0 HDR requires 1080p or 4k resolution")
		}
	case RunwayModelLTX25Fast:
		fps := spec.DefaultFPS
		if req.FPS != nil {
			fps = *req.FPS
		}
		if (req.Resolution == "1440p" || req.Resolution == "4k" || fps > 25) && req.DurationSeconds > 10 {
			return RunwayModelSpec{}, fmt.Errorf("LTX-2.5 Fast duration must be at most 10 seconds for %s at %d FPS", req.Resolution, fps)
		}
	}

	if req.OutputFormat != "" {
		if !spec.SupportsOutputFormat || !slices.Contains(spec.OutputFormats, req.OutputFormat) {
			if len(spec.OutputFormats) > 0 {
				return RunwayModelSpec{}, fmt.Errorf("output_format must be %s", strings.Join(spec.OutputFormats, " or "))
			}
			return RunwayModelSpec{}, fmt.Errorf("%s does not support output_format", spec.DisplayName)
		}
	}
	if req.FPS != nil {
		if !spec.SupportsFPS || !slices.Contains(spec.AllowedFPS, *req.FPS) {
			return RunwayModelSpec{}, fmt.Errorf("%s does not support fps=%d", spec.DisplayName, *req.FPS)
		}
	}
	return spec, nil
}

// BuildRunwayTaskPayload constructs the exact POST /v1/tasks taskType and options map
// matching Runway's web app schemas for all 41 supported video models.
func BuildRunwayTaskPayload(spec RunwayModelSpec, req RunwayCreateRequest, assetGroupID string, uploaded *RunwayUploadedAsset) (string, map[string]any, error) {
	hasImage := uploaded != nil && strings.TrimSpace(uploaded.URL) != ""
	if hasImage && !spec.SupportsImageToVideo {
		return "", nil, fmt.Errorf("%w: %s does not support image-to-video", ErrRunwayWebUnsupported, spec.DisplayName)
	}
	if !hasImage && !spec.SupportsTextToVideo {
		return "", nil, fmt.Errorf("%w: %s requires an input image (use /v1/image_to_video)", ErrRunwayWebUnsupported, spec.DisplayName)
	}

	taskType := spec.TaskType
	if hasImage && spec.I2VTaskType != "" {
		taskType = spec.I2VTaskType
	}

	options := map[string]any{
		"name":           spec.TaskNamePrefix + " - " + req.Prompt,
		"exploreMode":    false,
		"creationSource": "tool-mode",
		"assetGroupId":   assetGroupID,
	}

	audioEnabled := spec.DefaultAudio
	if req.GenerateAudio != nil {
		audioEnabled = *req.GenerateAudio
	}

	firstFrameRef := func(includeType bool) []map[string]any {
		item := map[string]any{"url": uploaded.URL}
		if uploaded.AssetID != "" {
			item["assetId"] = uploaded.AssetID
		}
		if includeType {
			item["type"] = "first_frame"
		}
		return []map[string]any{item}
	}

	switch spec.Style {
	case RunwayStyleSeedance25:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["aspectRatio"] = req.Ratio
		options["resolution"] = req.Resolution
		options["generateAudio"] = audioEnabled
		outFmt := spec.DefaultOutputFormat
		if req.OutputFormat != "" {
			outFmt = req.OutputFormat
		}
		options["output_format"] = outFmt
		if req.Seed != nil {
			options["seed"] = *req.Seed
		}
		if hasImage {
			options["referenceImages"] = firstFrameRef(true)
		}

	case RunwayStyleSeedance2:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["aspectRatio"] = req.Ratio
		options["resolution"] = req.Resolution
		options["generateAudio"] = audioEnabled
		if req.Seed != nil {
			options["seed"] = *req.Seed
		}
		if hasImage {
			options["referenceImages"] = firstFrameRef(true)
		}

	case RunwayStyleKling4:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["aspectRatio"] = req.Ratio
		options["resolution"] = req.Resolution
		if req.HDR != nil && *req.HDR {
			options["hdr"] = true
		}
		if hasImage {
			options["referenceImages"] = firstFrameRef(true)
		}

	case RunwayStyleKling4Flash:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["resolution"] = req.Resolution
		options["audio"] = true
		if hasImage {
			sf := map[string]any{"url": uploaded.URL}
			if uploaded.AssetID != "" {
				sf["assetId"] = uploaded.AssetID
			}
			options["startFrame"] = sf
		} else {
			options["aspectRatio"] = req.Ratio
		}

	case RunwayStyleKling3Turbo:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["resolution"] = req.Resolution
		if hasImage {
			options["referenceImages"] = firstFrameRef(false)
		} else {
			options["aspectRatio"] = req.Ratio
		}

	case RunwayStyleKling3Pixel:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["resolution"] = runwayPixelResolution(req.Resolution, req.Ratio)
		if hasImage {
			options["referenceImages"] = firstFrameRef(false)
		}

	case RunwayStyleKling26Pro:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["resolution"] = runwayPixelResolution("1080p", req.Ratio)
		options["sound"] = audioEnabled
		if hasImage {
			options["referenceImages"] = firstFrameRef(false)
		}

	case RunwayStyleKling25Turbo:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		if hasImage {
			options["referenceImages"] = firstFrameRef(false)
		} else {
			options["resolution"] = runwayKling25Resolution(req.Ratio)
		}

	case RunwayStyleGen45:
		w, h := runwayGen4Dimensions(req.Ratio)
		options["text_prompt"] = req.Prompt
		options["seconds"] = req.DurationSeconds
		options["width"] = w
		options["height"] = h
		options["watermark"] = false
		if req.Seed != nil {
			options["seed"] = *req.Seed
		}
		if req.FPS != nil {
			options["fps"] = *req.FPS
		}
		if hasImage {
			options["route"] = "k2v"
			options["keyframes"] = []map[string]any{{"image": uploaded.URL, "timestamp": 0}}
		} else if audioEnabled {
			options["route"] = "t2va"
		} else {
			options["route"] = "t2v"
		}

	case RunwayStyleGen4I2V:
		w, h := runwayGen4Dimensions(req.Ratio)
		options["text_prompt"] = req.Prompt
		options["seconds"] = req.DurationSeconds
		options["width"] = w
		options["height"] = h
		options["route"] = "i2v"
		options["watermark"] = false
		options["init_image"] = uploaded.URL
		if uploaded.AssetID != "" {
			options["imageAssetId"] = uploaded.AssetID
		}
		if req.Seed != nil {
			options["seed"] = *req.Seed
		}

	case RunwayStyleVeo31:
		options["text_prompt"] = req.Prompt
		options["seconds"] = req.DurationSeconds
		options["aspectRatio"] = req.Ratio
		options["resolution"] = req.Resolution
		options["noAudio"] = !audioEnabled
		if hasImage {
			options["route"] = "i2v"
			sf := map[string]any{"url": uploaded.URL}
			if uploaded.AssetID != "" {
				sf["assetId"] = uploaded.AssetID
			}
			options["startFrame"] = sf
		} else {
			options["route"] = "t2v"
		}

	case RunwayStyleGeminiOmni:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["aspectRatio"] = req.Ratio
		if !spec.OmitWireResolution {
			options["resolution"] = req.Resolution
		}
		if hasImage {
			options["referenceImages"] = firstFrameRef(true)
		}

	case RunwayStyleAlibabaRatio:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["ratio"] = req.Ratio
		options["resolution"] = req.Resolution
		options["generateAudio"] = audioEnabled
		if hasImage {
			options["referenceImages"] = firstFrameRef(true)
		}

	case RunwayStyleHappyHorse:
		options["model"] = spec.TaskType
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["resolution"] = strings.ToUpper(req.Resolution) // 720P / 1080P
		if hasImage {
			options["route"] = "i2v"
			options["referenceImages"] = firstFrameRef(false)
		} else {
			options["route"] = "t2v"
			options["ratio"] = req.Ratio
		}

	case RunwayStyleWan26:
		options["model"] = spec.TaskType
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["resolution"] = runwayPixelResolution(req.Resolution, req.Ratio)
		options["generateAudio"] = audioEnabled
		options["enhancePrompt"] = true
		options["shotType"] = "single"
		if hasImage {
			options["route"] = "i2v"
			options["referenceImages"] = firstFrameRef(false)
		} else {
			options["route"] = "t2v"
		}

	case RunwayStyleXAIVideo:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["aspectRatio"] = req.Ratio
		options["resolution"] = req.Resolution
		if hasImage {
			ref := map[string]any{"url": uploaded.URL, "type": "start_frame"}
			if uploaded.AssetID != "" {
				ref["assetId"] = uploaded.AssetID
			}
			if spec.ID == RunwayModelXAIVideo15 {
				ref["tag"] = ""
			}
			options["referenceImages"] = []map[string]any{ref}
		}

	case RunwayStyleXAIVideo15Lite:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["aspectRatio"] = req.Ratio
		options["resolution"] = req.Resolution
		if hasImage {
			sf := map[string]any{"url": uploaded.URL}
			if uploaded.AssetID != "" {
				sf["assetId"] = uploaded.AssetID
			}
			options["startFrame"] = sf
		}

	case RunwayStyleMinimaxRatio:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["ratio"] = req.Ratio
		options["resolution"] = strings.ToUpper(req.Resolution) // 480P / 768P / 2K
		if hasImage {
			options["referenceImages"] = firstFrameRef(true)
		}

	case RunwayStyleMinimaxMax:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["resolution"] = strings.ToUpper(req.Resolution) // 480P / 768P
		options["promptExpansionMode"] = "balanced"
		if req.Seed != nil {
			options["seed"] = *req.Seed
		}
		if hasImage {
			options["referenceImages"] = []map[string]any{{"url": uploaded.URL, "type": "first_frame"}}
		}

	case RunwayStyleLTX25:
		fps := spec.DefaultFPS
		if req.FPS != nil {
			fps = *req.FPS
		}
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["resolution"] = runwayLTXResolution(req.Resolution, req.Ratio)
		options["fps"] = fps
		options["generateAudio"] = audioEnabled
		if hasImage {
			options["referenceImages"] = firstFrameRef(true)
		}

	case RunwayStyleFlux3Video:
		options["textPrompt"] = req.Prompt
		options["duration"] = req.DurationSeconds
		options["aspectRatio"] = req.Ratio
		options["resolution"] = req.Resolution
		options["generateAudio"] = audioEnabled
		if hasImage {
			options["referenceImages"] = firstFrameRef(true)
		}

	default:
		return "", nil, fmt.Errorf("%w: unsupported style for %s", ErrRunwayWebUnsupported, spec.ID)
	}

	return taskType, options, nil
}

func runwayGen4Dimensions(ratio string) (int, int) {
	switch ratio {
	case "9:16":
		return 720, 1280
	case "1:1":
		return 960, 960
	case "4:3":
		return 1104, 832
	case "3:4":
		return 832, 1104
	case "21:9":
		return 1584, 672
	default:
		return 1280, 720
	}
}

func runwayPixelResolution(resolution, ratio string) string {
	switch resolution {
	case "4k":
		switch ratio {
		case "9:16":
			return "2160x3840"
		case "1:1":
			return "2880x2880"
		default:
			return "3840x2160"
		}
	case "1080p":
		switch ratio {
		case "9:16":
			return "1080x1920"
		case "1:1":
			return "1440x1440"
		default:
			return "1920x1080"
		}
	default: // 720p
		switch ratio {
		case "9:16":
			return "720x1280"
		case "1:1":
			return "960x960"
		default:
			return "1280x720"
		}
	}
}

func runwayKling25Resolution(ratio string) string {
	switch ratio {
	case "9:16":
		return "720x1280"
	case "1:1":
		return "720x720"
	default:
		return "1280x720"
	}
}

func runwayLTXResolution(resolution, ratio string) string {
	portrait := ratio == "9:16"
	switch resolution {
	case "4k":
		if portrait {
			return "2160x3840"
		}
		return "3840x2160"
	case "1440p":
		if portrait {
			return "1440x2560"
		}
		return "2560x1440"
	case "1080p":
		if portrait {
			return "1080x1920"
		}
		return "1920x1080"
	default:
		if portrait {
			return "720x1280"
		}
		return "1280x720"
	}
}
