//go:build embed

package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

const minGzipAssetBytes = 512

type cachedStaticGzipAsset struct {
	gz          []byte
	etag        string
	contentType string
	useGzip     bool
}

type staticGzipCache struct {
	distFS fs.FS
	mu     sync.RWMutex
	items  map[string]*cachedStaticGzipAsset
}

func newStaticGzipCache(distFS fs.FS) *staticGzipCache {
	return &staticGzipCache{
		distFS: distFS,
		items:  make(map[string]*cachedStaticGzipAsset, 64),
	}
}

func isCompressibleStaticPath(cleanPath string) bool {
	switch strings.ToLower(path.Ext(cleanPath)) {
	case ".js", ".mjs", ".css", ".svg", ".json", ".wasm", ".xml", ".txt", ".html", ".map":
		return true
	default:
		return false
	}
}

func clientAcceptsGzip(r *http.Request) bool {
	if r == nil {
		return false
	}
	ae := strings.ToLower(r.Header.Get("Accept-Encoding"))
	if !strings.Contains(ae, "gzip") {
		return false
	}
	// Respect explicit gzip;q=0 rejection.
	for _, part := range strings.Split(ae, ",") {
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "gzip") {
			continue
		}
		if strings.Contains(part, "q=0") && !strings.Contains(part, "q=0.") {
			return false
		}
		return true
	}
	return false
}

func detectStaticContentType(cleanPath string, raw []byte) string {
	switch strings.ToLower(path.Ext(cleanPath)) {
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json; charset=utf-8"
	case ".wasm":
		return "application/wasm"
	}
	if ct := mime.TypeByExtension(path.Ext(cleanPath)); ct != "" {
		return ct
	}
	return http.DetectContentType(raw)
}

func gzipBytes(raw []byte, level int) ([]byte, error) {
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, level)
	if err != nil {
		return nil, err
	}
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (c *staticGzipCache) getOrBuild(cleanPath string) (*cachedStaticGzipAsset, bool) {
	c.mu.RLock()
	entry, ok := c.items[cleanPath]
	c.mu.RUnlock()
	if ok {
		return entry, true
	}

	f, err := c.distFS.Open(cleanPath)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return nil, false
	}

	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, false
	}

	entry = &cachedStaticGzipAsset{
		contentType: detectStaticContentType(cleanPath, raw),
	}
	if len(raw) >= minGzipAssetBytes {
		if gz, gzErr := gzipBytes(raw, gzip.BestCompression); gzErr == nil && len(gz) < len(raw) {
			sum := sha256.Sum256(gz)
			entry.gz = gz
			entry.etag = `"` + hex.EncodeToString(sum[:8]) + `-gz"`
			entry.useGzip = true
		}
	}

	c.mu.Lock()
	if existing, exists := c.items[cleanPath]; exists {
		c.mu.Unlock()
		return existing, true
	}
	c.items[cleanPath] = entry
	c.mu.Unlock()
	return entry, true
}

func appendVaryAcceptEncoding(header http.Header) {
	existing := header.Get("Vary")
	if existing == "" {
		header.Set("Vary", "Accept-Encoding")
		return
	}
	for _, token := range strings.Split(existing, ",") {
		if strings.EqualFold(strings.TrimSpace(token), "Accept-Encoding") {
			return
		}
	}
	header.Set("Vary", existing+", Accept-Encoding")
}

// tryServeGzipStatic serves a pre-compressed embedded static asset when the
// client accepts gzip and no byte-range is requested.
func (s *FrontendServer) tryServeGzipStatic(c *gin.Context, cleanPath string) bool {
	if s == nil || s.gzipCache == nil {
		return false
	}
	if !isCompressibleStaticPath(cleanPath) {
		return false
	}
	appendVaryAcceptEncoding(c.Writer.Header())
	if (c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead) ||
		c.GetHeader("Range") != "" ||
		!clientAcceptsGzip(c.Request) {
		return false
	}

	entry, ok := s.gzipCache.getOrBuild(cleanPath)
	if !ok || !entry.useGzip {
		return false
	}

	applyStaticAssetCacheHeaders(c.Writer.Header(), cleanPath)
	c.Header("Content-Encoding", "gzip")
	c.Header("ETag", entry.etag)
	if match := strings.TrimSpace(c.GetHeader("If-None-Match")); match != "" && (match == entry.etag || match == "W/"+entry.etag) {
		c.Status(http.StatusNotModified)
		c.Abort()
		return true
	}

	c.Header("Content-Type", entry.contentType)
	c.Header("Content-Length", strconv.Itoa(len(entry.gz)))
	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		c.Abort()
		return true
	}
	c.Data(http.StatusOK, entry.contentType, entry.gz)
	c.Abort()
	return true
}

func writeHTMLResponse(c *gin.Context, content []byte) {
	appendVaryAcceptEncoding(c.Writer.Header())
	if len(content) >= minGzipAssetBytes && clientAcceptsGzip(c.Request) && c.Request.Method == http.MethodGet {
		if gz, err := gzipBytes(content, gzip.DefaultCompression); err == nil && len(gz) < len(content) {
			c.Header("Content-Encoding", "gzip")
			c.Header("Content-Length", strconv.Itoa(len(gz)))
			c.Data(http.StatusOK, "text/html; charset=utf-8", gz)
			return
		}
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", content)
}
