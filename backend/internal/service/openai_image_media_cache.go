package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	OpenAIImageMediaDefaultSignTTL   = 24 * time.Hour
	openAIImageMediaCacheTTL         = 24 * time.Hour
	openAIImageMediaMaxFileBytes     = 32 << 20   // 32 MiB safety ceiling per generated image
	openAIImageMediaMaxTotalBytes    = 1 << 30    // 1 GiB total cache budget
	openAIImageMediaPruneTargetBytes = 800 << 20  // prune down to 800 MiB
)

var (
	ErrOpenAIImageMediaNotFound = errors.New("generated image not found or expired")
	ErrOpenAIImageMediaTooLarge = errors.New("generated image exceeds cache size limit")
)

func (s *OpenAIGatewayService) imageMediaSigningKey() []byte {
	if s != nil && s.cfg != nil {
		if secret := strings.TrimSpace(s.cfg.JWT.Secret); secret != "" {
			mac := hmac.New(sha256.New, []byte(secret))
			_, _ = mac.Write([]byte("sub2api-openai-image-media-signing-key-v1"))
			return mac.Sum(nil)
		}
	}
	if s == nil {
		return []byte("sub2api-openai-image-media-nil-fallback")
	}
	s.imageMediaFallbackKeyOnce.Do(func() {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			sum := sha256.Sum256([]byte(fmt.Sprintf("openai-image-media-%d", time.Now().UnixNano())))
			buf = sum[:]
		}
		s.imageMediaFallbackKey = buf
	})
	return s.imageMediaFallbackKey
}

func (s *OpenAIGatewayService) computeImageMediaSignature(mediaID string, expUnix int64) string {
	mac := hmac.New(sha256.New, s.imageMediaSigningKey())
	_, _ = fmt.Fprintf(mac, "%s\n%d", strings.TrimSpace(mediaID), expUnix)
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *OpenAIGatewayService) imageMediaCacheDir() string {
	if s != nil && strings.TrimSpace(s.imageMediaDirOverride) != "" {
		return strings.TrimSpace(s.imageMediaDirOverride)
	}
	if s != nil && s.cfg != nil {
		if dir := strings.TrimSpace(s.cfg.Pricing.DataDir); dir != "" {
			return filepath.Join(dir, "openai-image-media")
		}
	}
	if envDir := strings.TrimSpace(os.Getenv("DATA_DIR")); envDir != "" {
		return filepath.Join(envDir, "openai-image-media")
	}
	return filepath.Join(os.TempDir(), "sub2api-openai-image-media")
}

// SetImageMediaCacheDirForTest overrides the generated-image cache directory in tests.
func (s *OpenAIGatewayService) SetImageMediaCacheDirForTest(dir string) {
	if s != nil {
		s.imageMediaDirOverride = dir
	}
}

func normalizeOpenAIImageMediaExt(formatHint string, raw []byte) (string, string) {
	switch strings.ToLower(strings.TrimSpace(formatHint)) {
	case "jpeg", "jpg", "image/jpeg":
		return "jpg", "image/jpeg"
	case "webp", "image/webp":
		return "webp", "image/webp"
	case "png", "image/png":
		return "png", "image/png"
	}
	detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(raw), ";")[0]))
	switch detected {
	case "image/jpeg":
		return "jpg", "image/jpeg"
	case "image/webp":
		return "webp", "image/webp"
	default:
		return "png", "image/png"
	}
}

func sanitizeOpenAIImageMediaID(mediaID string) string {
	mediaID = strings.TrimSpace(mediaID)
	if mediaID == "" || len(mediaID) > 64 {
		return ""
	}
	for _, r := range mediaID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return ""
	}
	if strings.Contains(mediaID, "..") {
		return ""
	}
	return mediaID
}

// StoreOpenAIImageMedia writes generated image bytes to the local cache and returns
// a time-limited HMAC-signed proxy URL served at /v1/images/media/:media_id.
func (s *OpenAIGatewayService) StoreOpenAIImageMedia(raw []byte, formatHint, baseURL string, ttl time.Duration) (string, string, error) {
	if len(raw) == 0 {
		return "", "", ErrOpenAIImageMediaNotFound
	}
	if len(raw) > openAIImageMediaMaxFileBytes {
		return "", "", ErrOpenAIImageMediaTooLarge
	}
	ext, _ := normalizeOpenAIImageMediaExt(formatHint, raw)
	mediaID := strings.ReplaceAll(uuid.NewString(), "-", "") + "." + ext

	dir := s.imageMediaCacheDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", "", fmt.Errorf("create image media cache dir: %w", err)
	}
	targetPath := filepath.Join(dir, mediaID)
	tmpPath := targetPath + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0o600); err != nil {
		return "", "", fmt.Errorf("write image media cache file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", "", fmt.Errorf("commit image media cache file: %w", err)
	}
	go s.pruneImageMediaCache(dir)

	signedURL := s.SignOpenAIImageMediaURL(mediaID, baseURL, ttl)
	return mediaID, signedURL, nil
}

// SignOpenAIImageMediaURL builds a signed URL for a cached generated image.
func (s *OpenAIGatewayService) SignOpenAIImageMediaURL(mediaID, baseURL string, ttl time.Duration) string {
	cleanID := sanitizeOpenAIImageMediaID(mediaID)
	if cleanID == "" {
		return ""
	}
	if ttl <= 0 {
		ttl = OpenAIImageMediaDefaultSignTTL
	}
	expUnix := time.Now().UTC().Add(ttl).Unix()
	sig := s.computeImageMediaSignature(cleanID, expUnix)
	path := "/v1/images/media/" + url.PathEscape(cleanID) +
		"?exp=" + strconv.FormatInt(expUnix, 10) +
		"&sig=" + sig
	trimmedBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmedBase == "" {
		return path
	}
	return trimmedBase + path
}

// VerifyOpenAIImageMediaSignature validates an HMAC-signed generated-image URL.
func (s *OpenAIGatewayService) VerifyOpenAIImageMediaSignature(mediaID, expStr, sig string) bool {
	cleanID := sanitizeOpenAIImageMediaID(mediaID)
	if cleanID == "" || strings.TrimSpace(expStr) == "" || strings.TrimSpace(sig) == "" {
		return false
	}
	expUnix, err := strconv.ParseInt(strings.TrimSpace(expStr), 10, 64)
	if err != nil || expUnix < time.Now().UTC().Unix() {
		return false
	}
	expected := s.computeImageMediaSignature(cleanID, expUnix)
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

// LookupOpenAIImageMedia locates a cached generated image on disk and returns its path and MIME type.
func (s *OpenAIGatewayService) LookupOpenAIImageMedia(mediaID string) (string, string, error) {
	cleanID := sanitizeOpenAIImageMediaID(mediaID)
	if cleanID == "" {
		return "", "", ErrOpenAIImageMediaNotFound
	}
	targetPath := filepath.Join(s.imageMediaCacheDir(), cleanID)
	info, err := os.Stat(targetPath)
	if err != nil || info.IsDir() || info.Size() <= 0 {
		return "", "", ErrOpenAIImageMediaNotFound
	}
	if time.Since(info.ModTime()) > openAIImageMediaCacheTTL {
		_ = os.Remove(targetPath)
		return "", "", ErrOpenAIImageMediaNotFound
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(cleanID)), ".")
	_, contentType := normalizeOpenAIImageMediaExt(ext, nil)
	return targetPath, contentType, nil
}

func (s *OpenAIGatewayService) pruneImageMediaCache(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type fileEntry struct {
		path    string
		size    int64
		modTime time.Time
	}
	now := time.Now()
	var (
		files     []fileEntry
		totalSize int64
	)
	for _, entry := range entries {
		if entry.IsDir() || strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		fullPath := filepath.Join(dir, entry.Name())
		if now.Sub(info.ModTime()) > openAIImageMediaCacheTTL {
			_ = os.Remove(fullPath)
			continue
		}
		totalSize += info.Size()
		files = append(files, fileEntry{path: fullPath, size: info.Size(), modTime: info.ModTime()})
	}
	if totalSize <= openAIImageMediaMaxTotalBytes {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.Before(files[j].modTime)
	})
	for _, f := range files {
		if totalSize <= openAIImageMediaPruneTargetBytes {
			break
		}
		if os.Remove(f.path) == nil {
			totalSize -= f.size
		}
	}
}

// ResolveOpenAIImageBridgeTarget checks whether requestedModel is a GPT image-generation model
// directly or maps via channel/account model_mapping to a GPT image-generation model
// (e.g., a chat-client friendly alias such as "gpt-draw-2" -> "gpt-image-2").
func (s *OpenAIGatewayService) ResolveOpenAIImageBridgeTarget(ctx context.Context, group *Group, requestedModel string) (string, bool) {
	model := strings.TrimSpace(requestedModel)
	if model == "" {
		return "", false
	}
	if IsGPTImageGenerationModel(model) {
		return model, true
	}
	if s == nil || group == nil {
		return "", false
	}
	if mapping, _ := s.ResolveChannelMappingAndRestrict(ctx, &group.ID, model); mapping.Mapped && IsGPTImageGenerationModel(mapping.MappedModel) {
		return strings.TrimSpace(mapping.MappedModel), true
	}
	if s.accountRepo == nil {
		return "", false
	}
	accounts, err := s.accountRepo.ListSchedulableByGroupID(ctx, group.ID)
	if err != nil || len(accounts) == 0 {
		return "", false
	}
	var resolvedTarget string
	for i := range accounts {
		acc := &accounts[i]
		if acc.Platform != PlatformOpenAI {
			continue
		}
		mapping := acc.GetModelMapping()
		if len(mapping) == 0 {
			continue
		}
		// Match explicit alias keys only (avoid treating catch-all "*" wildcards as image bridge aliases).
		for k, v := range mapping {
			if strings.Contains(k, "*") || !strings.EqualFold(strings.TrimSpace(k), model) {
				continue
			}
			target := strings.TrimSpace(v)
			if IsGPTImageGenerationModel(target) {
				if resolvedTarget == "" {
					resolvedTarget = target
				}
			} else if target != "" {
				// Another active account maps this alias to a non-image model; do not hijack.
				return "", false
			}
		}
	}
	if resolvedTarget != "" {
		return resolvedTarget, true
	}
	return "", false
}
