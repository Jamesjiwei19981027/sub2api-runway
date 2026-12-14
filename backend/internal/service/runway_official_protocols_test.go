package service

import (
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeOfficialVideoRequest_DashScopeHappyWan(t *testing.T) {
	// Exact payload shape from HappyWan.js (t2v + i2v)
	t2vBody := []byte(`{
		"model": "happywan",
		"input": {
			"prompt": "一只橘猫在阳光明亮的日式庭院里缓慢走过"
		},
		"parameters": {
			"reference_task_type": "auto",
			"resolution": "720P",
			"ratio": "16:9",
			"duration": 2,
			"audio": false,
			"output_format": "mp4",
			"watermark": false
		}
	}`)
	norm, err := NormalizeOfficialVideoRequest(t2vBody, OfficialVideoRequestOptions{Protocol: RunwayProtocolDashScope})
	require.NoError(t, err)
	require.Equal(t, RunwayModelHappyWan, norm.Model)
	parsed, err := ParseRunwayRequest(norm.Body)
	require.NoError(t, err)
	require.Equal(t, RunwayModelHappyWan, parsed.Model)
	require.Equal(t, "720p", parsed.Resolution)
	require.Equal(t, "16:9", parsed.Ratio)
	require.Equal(t, 2, parsed.DurationSeconds)
	require.NotNil(t, parsed.GenerateAudio)
	require.False(t, *parsed.GenerateAudio)

	i2vBody := []byte(`{
		"model": "wan3.0-i2v",
		"input": {
			"prompt": "镜头缓慢推进",
			"media": [
				{"type": "first_frame", "url": "https://example.com/start.png"},
				{"type": "last_frame", "url": "https://example.com/end.png"}
			]
		},
		"parameters": {
			"size": "1280*720",
			"duration": 5
		}
	}`)
	normI2V, err := NormalizeOfficialVideoRequest(i2vBody, OfficialVideoRequestOptions{Protocol: RunwayProtocolDashScope})
	require.NoError(t, err)
	parsedI2V, err := ParseRunwayRequest(normI2V.Body)
	require.NoError(t, err)
	require.Equal(t, RunwayModelWan30, parsedI2V.Model)
	require.Equal(t, "https://example.com/start.png", parsedI2V.ImageURL)
	require.Equal(t, "https://example.com/end.png", parsedI2V.EndFrameURL)
	require.Equal(t, "720p", parsedI2V.Resolution)
	require.Equal(t, "16:9", parsedI2V.Ratio)
}

func TestNormalizeOfficialVideoRequest_ArkSeedance(t *testing.T) {
	body := []byte(`{
		"model": "doubao-seedance-2-5-260628",
		"content": [
			{"type": "text", "text": "海浪拍打礁石 --rs 1080p --rt 9:16 --dur 6 --seed 42 --wm false"},
			{"type": "image_url", "image_url": {"url": "https://example.com/ref1.jpg"}, "role": "reference_image"},
			{"type": "image_url", "image_url": {"url": "https://example.com/ref2.jpg"}, "role": "reference_image"}
		],
		"generate_audio": true
	}`)
	norm, err := NormalizeOfficialVideoRequest(body, OfficialVideoRequestOptions{Protocol: RunwayProtocolArkSeedance})
	require.NoError(t, err)
	parsed, err := ParseRunwayRequest(norm.Body)
	require.NoError(t, err)
	require.Equal(t, RunwayModelSeedance25, parsed.Model)
	require.Equal(t, "海浪拍打礁石", parsed.Prompt)
	require.Equal(t, "1080p", parsed.Resolution)
	require.Equal(t, "9:16", parsed.Ratio)
	require.Equal(t, 6, parsed.DurationSeconds)
	require.NotNil(t, parsed.Seed)
	require.Equal(t, int64(42), *parsed.Seed)
	require.Len(t, parsed.ReferenceImages, 2)
}

func TestNormalizeOfficialVideoRequest_Kling(t *testing.T) {
	// Minimal PNG header encoded as raw base64 (no data: prefix, as Kling official API allows)
	rawPNG := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, make([]byte, 24)...)
	rawB64 := base64.StdEncoding.EncodeToString(rawPNG)

	payload, _ := json.Marshal(map[string]any{
		"model_name":       "kling-v4",
		"prompt":           "Character from <<<image_1>>> walks into <<<image_2>>>",
		"image":            rawB64,
		"image_tail":       "https://example.com/tail.jpg",
		"image_list":       []map[string]any{{"image": "https://example.com/r1.jpg"}, {"image": "https://example.com/r2.jpg"}},
		"mode":             "pro",
		"aspect_ratio":     "16:9",
		"duration":         "5",
		"external_task_id": "kling-idem-001",
	})
	norm, err := NormalizeOfficialVideoRequest(payload, OfficialVideoRequestOptions{
		Protocol:       RunwayProtocolKling,
		IsImageToVideo: true,
	})
	require.NoError(t, err)
	require.Equal(t, "kling-idem-001", norm.FallbackIdempotency)

	parsed, err := ParseRunwayRequest(norm.Body)
	require.NoError(t, err)
	require.Equal(t, RunwayModelKling4, parsed.Model)
	require.Equal(t, "Character from @图片1 walks into @图片2", parsed.Prompt)
	require.Equal(t, "1080p", parsed.Resolution)
	require.Equal(t, 5, parsed.DurationSeconds)
	require.Equal(t, "data:image/png;base64,"+rawB64, parsed.ImageDataURL)
	require.Equal(t, "https://example.com/tail.jpg", parsed.EndFrameURL)
	require.Len(t, parsed.ReferenceImages, 2)
}

func TestNormalizeOfficialVideoRequest_MiniMaxVeoLTX(t *testing.T) {
	// MiniMax Hailuo
	mmBody := []byte(`{
		"model": "MiniMax-Hailuo-3.0",
		"prompt": "A red paper kite rising into the sunset sky",
		"first_frame_image": "https://example.com/kite.jpg",
		"resolution": "768P",
		"duration": 6
	}`)
	mmNorm, err := NormalizeOfficialVideoRequest(mmBody, OfficialVideoRequestOptions{Protocol: RunwayProtocolMiniMax})
	require.NoError(t, err)
	mmParsed, err := ParseRunwayRequest(mmNorm.Body)
	require.NoError(t, err)
	require.Equal(t, RunwayModelMinimaxH3, mmParsed.Model)
	require.Equal(t, "768p", mmParsed.Resolution)
	require.Equal(t, 6, mmParsed.DurationSeconds)

	// Google Veo LRO (1080p requires 8 seconds on Veo 3.1)
	veoBody := []byte(`{
		"instances": [{"prompt": "Drone flying over coastal highway"}],
		"parameters": {"aspectRatio": "16:9", "resolution": "1080p", "durationSeconds": 8, "generateAudio": true}
	}`)
	veoNorm, err := NormalizeOfficialVideoRequest(veoBody, OfficialVideoRequestOptions{
		Protocol:   RunwayProtocolGoogleVeo,
		RouteModel: "veo-3.1-generate-preview",
	})
	require.NoError(t, err)
	veoParsed, err := ParseRunwayRequest(veoNorm.Body)
	require.NoError(t, err)
	require.Equal(t, RunwayModelVeo31, veoParsed.Model)
	require.Equal(t, "1080p", veoParsed.Resolution)
	require.Equal(t, 8, veoParsed.DurationSeconds)

	// Lightricks LTX
	ltxBody := []byte(`{
		"model": "ltx-2-5-pro",
		"prompt": "Misty mountain valley at golden hour",
		"resolution": "1920x1080",
		"duration": 8,
		"generate_audio": true
	}`)
	ltxNorm, err := NormalizeOfficialVideoRequest(ltxBody, OfficialVideoRequestOptions{Protocol: RunwayProtocolLTX})
	require.NoError(t, err)
	ltxParsed, err := ParseRunwayRequest(ltxNorm.Body)
	require.NoError(t, err)
	require.Equal(t, RunwayModelLTX25Pro, ltxParsed.Model)
	require.Equal(t, "1080p", ltxParsed.Resolution)
	require.Equal(t, "16:9", ltxParsed.Ratio)
	require.Equal(t, 8, ltxParsed.DurationSeconds)
}
