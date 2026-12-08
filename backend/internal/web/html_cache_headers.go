//go:build embed || unit

package web

import "net/http"

// applyHTMLNoCacheHeaders instructs browsers to revalidate settings-injected
// HTML (via ETag/304) without setting `no-store`, so browser back/forward cache
// (bfcache) and tab restoration keep working smoothly across background/foreground
// transitions. CDN/edge caches still receive explicit `no-store` directives so
// settings changes take effect immediately for every user.
func applyHTMLNoCacheHeaders(header http.Header) {
	header.Set("Cache-Control", "no-cache, must-revalidate")
	header.Set("Pragma", "no-cache")
	header.Set("Expires", "0")
	header.Set("CDN-Cache-Control", "no-store")
	header.Set("Surrogate-Control", "no-store")
}
