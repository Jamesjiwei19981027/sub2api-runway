package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestNormalizeOpenAIMultimodalMediaRequest_AudioResponsesAndChat(t *testing.T) {
	// Fake MP3 header (ID3...)
	mp3Bytes := append([]byte{'I', 'D', '3', 0x03, 0x00}, make([]byte, 32)...)
	mp3B64 := base64.StdEncoding.EncodeToString(mp3Bytes)

	// 1. Responses nested input_audio {data, format:"mp3"} -> audio_url data:audio/mpeg;base64,...
	respBody, _ := json.Marshal(map[string]any{
		"model":  "gpt-6.3-astra",
		"stream": true,
		"input": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "input_text", "text": "Transcribe this audio."},
					map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": mp3B64, "format": "mp3"}},
				},
			},
		},
	})
	normalized, changed, err := NormalizeOpenAIMultimodalMediaRequest(context.Background(), respBody, APIProtocolResponses)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, "input_audio", gjson.GetBytes(normalized, "input.0.content.1.type").String())
	require.Equal(t, "data:audio/mpeg;base64,"+mp3B64, gjson.GetBytes(normalized, "input.0.content.1.audio_url").String())
	require.False(t, gjson.GetBytes(normalized, "input.0.content.1.input_audio").Exists())

	// 2. Chat Completions -> Responses conversion preserves MP3 audio_url
	chatBody, _ := json.Marshal(map[string]any{
		"model":  "gpt-6.3-astra",
		"stream": true,
		"messages": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "text", "text": "What is in this MP3?"},
					map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": mp3B64, "format": "mp3"}},
				},
			},
		},
	})
	var chatReq apicompat.ChatCompletionsRequest
	require.NoError(t, json.Unmarshal(chatBody, &chatReq))
	responsesReq, err := apicompat.ChatCompletionsToResponses(&chatReq)
	require.NoError(t, err)
	responsesJSON, err := json.Marshal(responsesReq)
	require.NoError(t, err)
	require.Equal(t, "input_audio", gjson.GetBytes(responsesJSON, "input.0.content.1.type").String())
	require.Equal(t, "data:audio/mpeg;base64,"+mp3B64, gjson.GetBytes(responsesJSON, "input.0.content.1.audio_url").String())

	// 3. Reverse bridge Responses -> Chat Completions restores input_audio {data, format:"mp3"}
	var decodedResp apicompat.ResponsesRequest
	require.NoError(t, json.Unmarshal(responsesJSON, &decodedResp))
	backChat, err := apicompat.ResponsesToChatCompletionsRequest(&decodedResp)
	require.NoError(t, err)
	backJSON, err := json.Marshal(backChat)
	require.NoError(t, err)
	require.Equal(t, "input_audio", gjson.GetBytes(backJSON, "messages.0.content.1.type").String())
	require.Equal(t, mp3B64, gjson.GetBytes(backJSON, "messages.0.content.1.input_audio.data").String())
	require.Equal(t, "mp3", gjson.GetBytes(backJSON, "messages.0.content.1.input_audio.format").String())
}

func TestNormalizeOpenAIMultimodalMediaRequest_VideoFrameExtractionGIF(t *testing.T) {
	// Build a valid 3-frame animated GIF in memory (no ffmpeg needed).
	palette := color.Palette{
		color.RGBA{255, 0, 0, 255},
		color.RGBA{0, 255, 0, 255},
		color.RGBA{0, 0, 255, 255},
	}
	anim := &gif.GIF{}
	for i := 0; i < 3; i++ {
		img := image.NewPaletted(image.Rect(0, 0, 8, 8), palette)
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				img.SetColorIndex(x, y, uint8(i))
			}
		}
		anim.Image = append(anim.Image, img)
		anim.Delay = append(anim.Delay, 50)
	}
	var gifBuf bytes.Buffer
	require.NoError(t, gif.EncodeAll(&gifBuf, anim))
	gifDataURI := "data:image/gif;base64," + base64.StdEncoding.EncodeToString(gifBuf.Bytes())

	// Responses video_url -> extracted input_image frames
	respBody, _ := json.Marshal(map[string]any{
		"model":  "gpt-6.3-astra",
		"stream": true,
		"input": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "input_text", "text": "What colors appear in this video?"},
					map[string]any{"type": "video_url", "video_url": map[string]any{"url": gifDataURI, "max_frames": 3}},
				},
			},
		},
	})
	normResp, changed, err := NormalizeOpenAIMultimodalMediaRequest(context.Background(), respBody, APIProtocolResponses)
	require.NoError(t, err)
	require.True(t, changed)
	parts := gjson.GetBytes(normResp, "input.0.content").Array()
	// 1 original text + 1 frame hint + 3 extracted frames = 5 parts
	require.Len(t, parts, 5)
	require.Equal(t, "input_image", parts[2].Get("type").String())
	require.Contains(t, parts[2].Get("image_url").String(), "data:image/jpeg;base64,")

	// Chat Completions video_url -> extracted image_url frames
	chatBody, _ := json.Marshal(map[string]any{
		"model":  "gpt-6.3-astra",
		"stream": true,
		"messages": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "text", "text": "Summarize this video."},
					map[string]any{"type": "video_url", "video_url": map[string]any{"url": gifDataURI, "max_frames": 2}},
				},
			},
		},
	})
	normChat, changed, err := NormalizeOpenAIMultimodalMediaRequest(context.Background(), chatBody, APIProtocolChatCompletions)
	require.NoError(t, err)
	require.True(t, changed)
	chatParts := gjson.GetBytes(normChat, "messages.0.content").Array()
	// 1 original text + 1 hint + 2 extracted frames = 4 parts
	require.Len(t, chatParts, 4)
	require.Equal(t, "image_url", chatParts[2].Get("type").String())
	require.Contains(t, chatParts[2].Get("image_url.url").String(), "data:image/jpeg;base64,")
}

func TestNormalizeOpenAIMultimodalMediaRequest_VideoFrameExtractionMP4WithFFmpeg(t *testing.T) {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed in test environment")
	}
	tmpDir := t.TempDir()
	mp4Path := filepath.Join(tmpDir, "sample.mp4")
	cmd := exec.Command(ffmpegPath, "-y", "-f", "lavfi", "-i", "color=c=red:s=64x64:d=1.2", "-pix_fmt", "yuv420p", mp4Path)
	out, runErr := cmd.CombinedOutput()
	require.NoErrorf(t, runErr, "ffmpeg generate mp4 failed: %s", string(out))

	mp4Bytes, readErr := os.ReadFile(mp4Path)
	require.NoError(t, readErr)
	mp4URI := "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(mp4Bytes)

	body, _ := json.Marshal(map[string]any{
		"model": "gpt-6.3-astra",
		"input": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "input_text", "text": "Describe the color."},
					map[string]any{"type": "input_video", "video_url": mp4URI, "max_frames": 3},
				},
			},
		},
	})
	norm, changed, err := NormalizeOpenAIMultimodalMediaRequest(context.Background(), body, APIProtocolResponses)
	require.NoError(t, err)
	require.True(t, changed)
	parts := gjson.GetBytes(norm, "input.0.content").Array()
	require.GreaterOrEqual(t, len(parts), 3)
	require.Equal(t, "input_image", parts[2].Get("type").String())
	require.Contains(t, parts[2].Get("image_url").String(), "data:image/jpeg;base64,")
}

func TestNormalizeOpenAIMultimodalMediaRequest_GuardsAndFastPath(t *testing.T) {
	// Plain text fast path: untouched, no error
	plain := []byte(`{"model":"gpt-6.3-astra","input":"hello"}`)
	out, changed, err := NormalizeOpenAIMultimodalMediaRequest(context.Background(), plain, APIProtocolResponses)
	require.NoError(t, err)
	require.False(t, changed)
	require.Equal(t, plain, out)

	// SSRF protection on loopback audio URL
	ssrf := []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_audio","audio_url":"http://127.0.0.1:8080/secret.mp3"}]}]}`)
	_, _, err = NormalizeOpenAIMultimodalMediaRequest(context.Background(), ssrf, APIProtocolResponses)
	require.Error(t, err)
	var mmErr *MultimodalMediaError
	require.ErrorAs(t, err, &mmErr)

	// SSRF protection on CGNAT (100.64.0.0/10) internal cloud IP
	ssrfCGNAT := []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_audio","audio_url":"http://100.64.0.10/internal.mp3"}]}]}`)
	_, _, err = NormalizeOpenAIMultimodalMediaRequest(context.Background(), ssrfCGNAT, APIProtocolResponses)
	require.Error(t, err)
	require.ErrorAs(t, err, &mmErr)
}
