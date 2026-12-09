package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestServeRunwayHelperUserScript_DynamicOrigin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/v1/runway/helper.user.js", ServeRunwayHelperUserScript)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/runway/helper.user.js", nil)
	req.Host = "dumisy.cn"
	req.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("unexpected content-type: %q", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); cd != "" {
		t.Fatalf("must not force attachment download so Tampermonkey/Violentmonkey intercepts .user.js, got %q", cd)
	}

	body := w.Body.String()
	for _, want := range []string{
		"// ==UserScript==",
		"// @version      2.0.0",
		"// @inject-into  page",
		"// @match        https://app.runwayml.com/*",
		"// @match        https://auth.runwayml.com/*",
		"// @match        https://dumisy.cn/*",
		"// @grant        GM_addValueChangeListener",
		"sub2api_runway_helper_pull",
		"short_jwt",
		"sub2api_runway_token",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("script missing expected marker %q", want)
		}
	}
}

func TestServeRunwayHelperUserScript_RejectsMalformedHost(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/v1/runway/helper.user.js", ServeRunwayHelperUserScript)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/runway/helper.user.js", nil)
	req.Host = "evil.com/*\n// @grant none"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	body := w.Body.String()
	if strings.Contains(body, "evil.com") {
		t.Fatalf("malformed host must not be injected into userscript header")
	}
	if !strings.Contains(body, "// @match        http://127.0.0.1/*") {
		t.Fatalf("expected safe port-less MV3 localhost fallback match")
	}
}

func TestServeRunwayHelperUserScript_StripsPortForMV3Compatibility(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/v1/runway/helper.user.js", ServeRunwayHelperUserScript)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/runway/helper.user.js", nil)
	req.Host = "127.0.0.1:18088"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	body := w.Body.String()
	if strings.Contains(body, "127.0.0.1:18088") {
		t.Fatalf("expected port to be stripped for Chromium MV3 userScripts compatibility")
	}
	if !strings.Contains(body, "// @match        http://127.0.0.1/*") {
		t.Fatalf("expected port-less @match for 127.0.0.1")
	}
}
