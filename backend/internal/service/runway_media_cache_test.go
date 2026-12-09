package service

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestRunwayMediaSignatureSignAndVerify(t *testing.T) {
	svc := &RunwayVideoService{
		gateway: &OpenAIGatewayService{
			cfg: &config.Config{
				JWT: config.JWTConfig{Secret: "test-jwt-secret-runway-media"},
			},
		},
	}

	signed := svc.SignMediaURL("runway:task-abc-123", "https://dumisy.cn/", time.Hour)
	require.Contains(t, signed, "https://dumisy.cn/v1/runway/media/task-abc-123?")

	u, err := url.Parse(signed)
	require.NoError(t, err)
	exp := u.Query().Get("exp")
	sig := u.Query().Get("sig")
	require.NotEmpty(t, exp)
	require.NotEmpty(t, sig)

	// Both bare and prefixed IDs verify identically via RunwayTaskKey normalization.
	require.True(t, svc.VerifyMediaSignature("task-abc-123", exp, sig))
	require.True(t, svc.VerifyMediaSignature("runway:task-abc-123", exp, sig))

	// Tampered task ID, signature, expired timestamp, or empty ID must fail.
	require.False(t, svc.VerifyMediaSignature("task-other-999", exp, sig))
	require.False(t, svc.VerifyMediaSignature("task-abc-123", exp, sig+"00"))
	require.False(t, svc.VerifyMediaSignature("task-abc-123", strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10), sig))
	require.False(t, svc.VerifyMediaSignature("", exp, sig))
	require.Empty(t, svc.SignMediaURL("   ", "https://dumisy.cn", time.Hour))
}

func TestRunwayMediaEnsureCachedMediaAndSingleflight(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789abcdef"), 1024) // 16 KiB fake MP4 bytes
	var upstreamHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		time.Sleep(40 * time.Millisecond)
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer upstream.Close()

	cacheDir := t.TempDir()
	svc := &RunwayVideoService{}
	svc.SetMediaCacheDirForTest(cacheDir)
	svc.SetMediaHTTPClientForTest(upstream.Client())

	job := &RunwayVideoJob{
		ID:      "runway:cache-demo-001",
		Status:  "succeeded",
		Settled: true,
		Task: RunwayTask{
			Status:   "succeeded",
			VideoURL: upstream.URL + "/demo.mp4",
		},
	}

	// 8 concurrent callers should share a single upstream download via singleflight.
	const callers = 8
	var wg sync.WaitGroup
	paths := make([]string, callers)
	errs := make([]error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			p, ct, err := svc.EnsureCachedMedia(context.Background(), job)
			if err == nil && ct != "video/mp4" {
				t.Errorf("unexpected content-type: %s", ct)
			}
			paths[idx] = p
			errs[idx] = err
		}(i)
	}
	wg.Wait()

	for i := 0; i < callers; i++ {
		require.NoError(t, errs[i])
		require.NotEmpty(t, paths[i])
		require.Equal(t, paths[0], paths[i])
	}
	require.Equal(t, int32(1), upstreamHits.Load(), "singleflight must coalesce concurrent downloads")

	// Second read hits disk cache without touching upstream again.
	cachedPath, _, err := svc.EnsureCachedMedia(context.Background(), job)
	require.NoError(t, err)
	require.Equal(t, paths[0], cachedPath)
	require.Equal(t, int32(1), upstreamHits.Load())

	diskBytes, err := os.ReadFile(cachedPath)
	require.NoError(t, err)
	require.Equal(t, payload, diskBytes)

	// Unsettled job must be rejected.
	_, _, err = svc.EnsureCachedMedia(context.Background(), &RunwayVideoJob{
		ID:      "runway:unsettled",
		Status:  "running",
		Settled: false,
	})
	require.ErrorIs(t, err, ErrRunwayMediaNotReady)

	// Expired cached file is cleaned up by cleanupRunwayMediaCache.
	staleFile := filepath.Join(cacheDir, "stale-old-video.mp4")
	require.NoError(t, os.WriteFile(staleFile, []byte("old"), 0o644))
	oldTime := time.Now().Add(-48 * time.Hour)
	require.NoError(t, os.Chtimes(staleFile, oldTime, oldTime))
	cleanupRunwayMediaCache(cacheDir)
	_, statErr := os.Stat(staleFile)
	require.True(t, os.IsNotExist(statErr), "stale cache file older than 24h should be pruned")
}
