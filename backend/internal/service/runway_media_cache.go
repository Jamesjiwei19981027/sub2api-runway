package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
)

const (
	RunwayMediaDefaultSignTTL   = 24 * time.Hour
	runwayMediaCacheTTL         = 24 * time.Hour
	runwayMediaMaxFileBytes     = 200 << 20 // 200 MiB safety ceiling per video
	runwayMediaMaxTotalBytes    = 2 << 30   // 2 GiB total cache budget
	runwayMediaPruneTargetBytes = 1600 << 20
	runwayMediaDownloadTimeout  = 3 * time.Minute
	runwayMediaPrefetchTimeout  = 2 * time.Minute
)

var (
	ErrRunwayMediaNotReady   = errors.New("runway video is not ready")
	ErrRunwayMediaTooLarge   = errors.New("runway video exceeds size limit")
	ErrRunwayMediaInvalidURL = errors.New("runway upstream video URL is invalid")
)

func (s *RunwayVideoService) mediaSigningKey() []byte {
	if s != nil && s.gateway != nil && s.gateway.cfg != nil {
		if secret := strings.TrimSpace(s.gateway.cfg.JWT.Secret); secret != "" {
			mac := hmac.New(sha256.New, []byte(secret))
			_, _ = mac.Write([]byte("sub2api-runway-media-signing-key-v1"))
			return mac.Sum(nil)
		}
	}
	if s == nil {
		return []byte("sub2api-runway-media-nil-fallback")
	}
	s.mediaFallbackKeyOnce.Do(func() {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			sum := sha256.Sum256([]byte(fmt.Sprintf("runway-media-%d", time.Now().UnixNano())))
			buf = sum[:]
		}
		s.mediaFallbackKey = buf
	})
	return s.mediaFallbackKey
}

func (s *RunwayVideoService) computeMediaSignature(taskID string, expUnix int64) string {
	canonicalID := RunwayTaskKey(taskID)
	mac := hmac.New(sha256.New, s.mediaSigningKey())
	_, _ = fmt.Fprintf(mac, "%s\n%d", canonicalID, expUnix)
	return hex.EncodeToString(mac.Sum(nil))
}

// SignMediaURL builds a time-limited HMAC-authenticated media proxy URL served
// directly by this Sub2API instance (with local caching and HTTP Range support).
func (s *RunwayVideoService) SignMediaURL(taskID, baseURL string, ttl time.Duration) string {
	trimmedID := strings.TrimSpace(taskID)
	if trimmedID == "" {
		return ""
	}
	canonicalID := RunwayTaskKey(trimmedID)
	if ttl <= 0 {
		ttl = RunwayMediaDefaultSignTTL
	}
	expUnix := time.Now().UTC().Add(ttl).Unix()
	sig := s.computeMediaSignature(canonicalID, expUnix)
	// Strip the "runway:" prefix in the path segment to avoid %3A escaping across
	// proxies/markdown renderers; VerifyMediaSignature & FindByIDUnscoped normalize
	// both bare and prefixed forms via RunwayTaskKey.
	pathID := strings.TrimPrefix(canonicalID, "runway:")
	path := "/v1/runway/media/" + url.PathEscape(pathID) +
		"?exp=" + strconv.FormatInt(expUnix, 10) +
		"&sig=" + sig
	trimmedBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmedBase == "" {
		return path
	}
	return trimmedBase + path
}

// VerifyMediaSignature verifies an HMAC-signed media URL for taskID.
func (s *RunwayVideoService) VerifyMediaSignature(taskID, expStr, sig string) bool {
	trimmedID := strings.TrimSpace(taskID)
	if trimmedID == "" || strings.TrimSpace(expStr) == "" || strings.TrimSpace(sig) == "" {
		return false
	}
	canonicalID := RunwayTaskKey(trimmedID)
	expUnix, err := strconv.ParseInt(strings.TrimSpace(expStr), 10, 64)
	if err != nil || expUnix < time.Now().UTC().Unix() {
		return false
	}
	expected := s.computeMediaSignature(canonicalID, expUnix)
	provided, err := hex.DecodeString(strings.TrimSpace(sig))
	if err != nil {
		return false
	}
	expectedBytes, err := hex.DecodeString(expected)
	if err != nil {
		return false
	}
	return hmac.Equal(provided, expectedBytes)
}

func (s *RunwayVideoService) mediaCacheDir() string {
	if s != nil && strings.TrimSpace(s.mediaDirOverride) != "" {
		return strings.TrimSpace(s.mediaDirOverride)
	}
	if s != nil && s.gateway != nil && s.gateway.cfg != nil {
		if dir := strings.TrimSpace(s.gateway.cfg.Pricing.DataDir); dir != "" {
			return filepath.Join(dir, "runway-media")
		}
	}
	if envDir := strings.TrimSpace(os.Getenv("DATA_DIR")); envDir != "" {
		return filepath.Join(envDir, "runway-media")
	}
	return filepath.Join(os.TempDir(), "sub2api-runway-media")
}

// SetMediaCacheDirForTest overrides the local media cache directory (for unit tests).
func (s *RunwayVideoService) SetMediaCacheDirForTest(dir string) {
	if s != nil {
		s.mediaDirOverride = dir
	}
}

// SetMediaHTTPClientForTest injects a custom HTTP client for downloading upstream videos (for unit tests).
func (s *RunwayVideoService) SetMediaHTTPClientForTest(client *http.Client) {
	if s != nil {
		s.mediaHTTPClient = client
	}
}

func runwayMediaCachePath(dir, taskID string) string {
	sum := sha256.Sum256([]byte(RunwayTaskKey(taskID)))
	return filepath.Join(dir, hex.EncodeToString(sum[:16])+".mp4")
}

func (s *RunwayVideoService) mediaClient() *http.Client {
	if s != nil && s.mediaHTTPClient != nil {
		return s.mediaHTTPClient
	}
	return &http.Client{
		Timeout: runwayMediaDownloadTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
				return ErrRunwayMediaInvalidURL
			}
			return nil
		},
	}
}

// PrefetchMedia asynchronously warms the local disk cache right after a Runway
// task settles so user/agent downloads and browser previews hit local storage.
func (s *RunwayVideoService) PrefetchMedia(job *RunwayVideoJob) {
	if s == nil || job == nil || !job.Settled || job.Status != "succeeded" || strings.TrimSpace(job.Task.VideoURL) == "" {
		return
	}
	jobCopy := *job
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), runwayMediaPrefetchTimeout)
		defer cancel()
		if _, _, err := s.EnsureCachedMedia(ctx, &jobCopy); err != nil {
			logger.LegacyPrintf("service.runway", "media prefetch failed id=%s: %v", jobCopy.ID, err)
		}
	}()
}

// EnsureCachedMedia guarantees the finished Runway video exists in local cache
// and returns its file path and detected MIME type. Concurrent callers for the
// same task share a single upstream download via singleflight.
func (s *RunwayVideoService) EnsureCachedMedia(ctx context.Context, job *RunwayVideoJob) (string, string, error) {
	if s == nil || job == nil || !job.Settled || job.Status != "succeeded" {
		return "", "", ErrRunwayMediaNotReady
	}
	dir := s.mediaCacheDir()
	targetPath := runwayMediaCachePath(dir, job.ID)
	if info, err := os.Stat(targetPath); err == nil && info.Size() > 0 && time.Since(info.ModTime()) < runwayMediaCacheTTL {
		return targetPath, "video/mp4", nil
	}

	result, err, _ := s.mediaFlight.Do(job.ID, func() (any, error) {
		if info, statErr := os.Stat(targetPath); statErr == nil && info.Size() > 0 && time.Since(info.ModTime()) < runwayMediaCacheTTL {
			return targetPath, nil
		}
		if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
			return "", fmt.Errorf("create runway media cache dir: %w", mkErr)
		}

		videoURL := strings.TrimSpace(job.Task.VideoURL)
		statusCode, dlErr := s.downloadRunwayMediaToFile(ctx, videoURL, targetPath)
		// If upstream signed CloudFront URL expired (403/404/410), refresh task metadata once and retry.
		if dlErr != nil && (statusCode == http.StatusForbidden || statusCode == http.StatusNotFound || statusCode == http.StatusGone) {
			if refreshedURL := s.refreshUpstreamVideoURL(ctx, job); refreshedURL != "" && refreshedURL != videoURL {
				_, dlErr = s.downloadRunwayMediaToFile(ctx, refreshedURL, targetPath)
			}
		}
		if dlErr != nil {
			return "", dlErr
		}
		go cleanupRunwayMediaCache(dir)
		return targetPath, nil
	})
	if err != nil {
		return "", "", err
	}
	path, _ := result.(string)
	return path, "video/mp4", nil
}

func (s *RunwayVideoService) refreshUpstreamVideoURL(ctx context.Context, job *RunwayVideoJob) string {
	if s == nil || job == nil || job.AccountID <= 0 || strings.TrimSpace(job.UpstreamID) == "" || s.gateway == nil || s.gateway.accountRepo == nil {
		return ""
	}
	account, err := s.gateway.accountRepo.GetByID(ctx, job.AccountID)
	if err != nil || account == nil {
		return ""
	}
	task, err := RunwayAdapter().GetTask(ctx, s.session(account), job.UpstreamID)
	if err != nil || task.Status != "succeeded" || strings.TrimSpace(task.VideoURL) == "" {
		return ""
	}
	job.Task = task
	job.LastPolledAt = time.Now().UTC()
	if s.db != nil && job.Lease != "" {
		_ = s.save(ctx, job, 0)
	}
	return strings.TrimSpace(task.VideoURL)
}

func (s *RunwayVideoService) downloadRunwayMediaToFile(ctx context.Context, rawURL, targetPath string) (int, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return 0, ErrRunwayMediaInvalidURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return 0, err
	}
	resp, err := s.mediaClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("upstream video fetch returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > runwayMediaMaxFileBytes {
		return resp.StatusCode, ErrRunwayMediaTooLarge
	}

	tmpPath := targetPath + ".tmp." + uuid.NewString()
	tmpFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return resp.StatusCode, err
	}
	cleanupTmp := func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}

	written, copyErr := io.Copy(tmpFile, io.LimitReader(resp.Body, runwayMediaMaxFileBytes+1))
	if copyErr != nil {
		cleanupTmp()
		return resp.StatusCode, copyErr
	}
	if written <= 0 {
		cleanupTmp()
		return resp.StatusCode, errors.New("upstream returned empty video body")
	}
	if written > runwayMediaMaxFileBytes {
		cleanupTmp()
		return resp.StatusCode, ErrRunwayMediaTooLarge
	}
	if closeErr := tmpFile.Close(); closeErr != nil {
		_ = os.Remove(tmpPath)
		return resp.StatusCode, closeErr
	}
	if renameErr := os.Rename(tmpPath, targetPath); renameErr != nil {
		// On Windows os.Rename fails if target already exists; remove then retry.
		_ = os.Remove(targetPath)
		if retryErr := os.Rename(tmpPath, targetPath); retryErr != nil {
			_ = os.Remove(tmpPath)
			return resp.StatusCode, retryErr
		}
	}
	return resp.StatusCode, nil
}

// StreamUpstreamMedia streams the upstream video directly as a fallback when
// local disk caching is unavailable.
func (s *RunwayVideoService) StreamUpstreamMedia(ctx context.Context, job *RunwayVideoJob, rangeHeader string) (*http.Response, error) {
	if s == nil || job == nil || !job.Settled || job.Status != "succeeded" {
		return nil, ErrRunwayMediaNotReady
	}
	rawURL := strings.TrimSpace(job.Task.VideoURL)
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return nil, ErrRunwayMediaInvalidURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(rangeHeader) != "" {
		req.Header.Set("Range", rangeHeader)
	}
	return s.mediaClient().Do(req)
}

func cleanupRunwayMediaCache(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type cachedEntry struct {
		path    string
		size    int64
		modTime time.Time
	}
	now := time.Now()
	var kept []cachedEntry
	var totalBytes int64

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		fullPath := filepath.Join(dir, name)
		info, statErr := entry.Info()
		if statErr != nil {
			continue
		}
		// Remove orphaned temp files older than 10 minutes.
		if strings.Contains(name, ".tmp.") {
			if now.Sub(info.ModTime()) > 10*time.Minute {
				_ = os.Remove(fullPath)
			}
			continue
		}
		if !strings.HasSuffix(name, ".mp4") {
			continue
		}
		if now.Sub(info.ModTime()) > runwayMediaCacheTTL {
			_ = os.Remove(fullPath)
			continue
		}
		kept = append(kept, cachedEntry{
			path:    fullPath,
			size:    info.Size(),
			modTime: info.ModTime(),
		})
		totalBytes += info.Size()
	}

	if totalBytes <= runwayMediaMaxTotalBytes {
		return
	}
	sort.Slice(kept, func(i, j int) bool {
		return kept[i].modTime.Before(kept[j].modTime)
	})
	for _, item := range kept {
		if totalBytes <= runwayMediaPruneTargetBytes {
			break
		}
		if err := os.Remove(item.path); err == nil {
			totalBytes -= item.size
		}
	}
}
