package handler

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
)

const runwayHelperScriptVersion = "1.0.0"

var validHelperHostPattern = regexp.MustCompile(`^[a-zA-Z0-9.-]+(:[0-9]{1,5})?$`)

// resolveHelperMatchOrigin extracts a safe scheme://hostname origin (without port)
// so Chrome/Edge MV3 chrome.userScripts match patterns (e.g. Violentmonkey MV3) always match.
// Per Chromium Match Pattern spec, omitting the port matches all ports on that host.
func resolveHelperMatchOrigin(c *gin.Context) string {
	host := strings.TrimSpace(c.GetHeader("X-Forwarded-Host"))
	if idx := strings.Index(host, ","); idx >= 0 {
		host = strings.TrimSpace(host[:idx])
	}
	if host == "" {
		host = strings.TrimSpace(c.Request.Host)
	}
	if !validHelperHostPattern.MatchString(host) || strings.Contains(host, "..") {
		return ""
	}
	// Strip port number so MV3 match patterns remain strictly valid across all ports.
	if colon := strings.LastIndex(host, ":"); colon > 0 {
		host = host[:colon]
	}
	if host == "" {
		return ""
	}

	proto := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")))
	if idx := strings.Index(proto, ","); idx >= 0 {
		proto = strings.TrimSpace(proto[:idx])
	}
	if proto != "http" && proto != "https" {
		if c.Request.TLS != nil {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	return proto + "://" + host
}

// ServeRunwayHelperUserScript serves a dynamically matched Tampermonkey/Violentmonkey/ScriptCat
// Userscript (.user.js) that automatically captures the Runway session JWT after Google/Apple/Email
// login and sends it back to the Sub2API admin tab without manual copy/paste.
func ServeRunwayHelperUserScript(c *gin.Context) {
	origin := resolveHelperMatchOrigin(c)
	var matchLines []string
	matchLines = append(matchLines,
		"// @match        https://app.runwayml.com/*",
		"// @match        https://*.runwayml.com/*",
	)
	if origin != "" {
		matchLines = append(matchLines, fmt.Sprintf("// @match        %s/*", origin))
	} else {
		matchLines = append(matchLines,
			"// @match        http://127.0.0.1/*",
			"// @match        http://localhost/*",
		)
	}

	script := buildRunwayHelperUserScript(strings.Join(matchLines, "\n"))
	c.Header("Content-Type", "text/javascript; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.String(http.StatusOK, script)
}

func buildRunwayHelperUserScript(matchHeader string) string {
	return fmt.Sprintf(`// ==UserScript==
// @name         Sub2API Runway 自动登录同步助手
// @namespace    sub2api-runway-helper
// @version      %s
// @description  在 Runway 官方页完成 Google / Apple / 邮箱登录后，自动抓取最新会话 Token 并无感回传至 Sub2API 后台，无需复制粘贴。
%s
// @grant        GM_setValue
// @grant        GM_getValue
// @grant        GM_deleteValue
// @grant        GM_addValueChangeListener
// @grant        unsafeWindow
// @inject-into  auto
// @run-at       document-start
// ==/UserScript==

(function () {
  'use strict';

  var HELPER_VERSION = %q;
  var SESSION_KEY = 'sub2api_runway_login_session_v1';
  var CAPTURE_KEY = 'sub2api_runway_token_capture_v1';
  var SESSION_TTL_MS = 15 * 60 * 1000;
  var JWT_RE = /eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}/g;
  var pageWindow = typeof unsafeWindow !== 'undefined' ? unsafeWindow : window;
  var host = (window.location.hostname || '').toLowerCase();
  var isRunwayHost = host === 'app.runwayml.com' || host.endsWith('.runwayml.com');

  function safeGetValue(key, fallback) {
    try {
      if (typeof GM_getValue === 'function') {
        var val = GM_getValue(key, fallback);
        return val === undefined ? fallback : val;
      }
    } catch (_) {}
    return fallback;
  }

  function safeSetValue(key, value) {
    try {
      if (typeof GM_setValue === 'function') {
        GM_setValue(key, value);
      }
    } catch (_) {}
  }

  function safeDeleteValue(key) {
    try {
      if (typeof GM_deleteValue === 'function') {
        GM_deleteValue(key);
      }
    } catch (_) {}
  }

  function decodeJwtPayload(token) {
    try {
      var parts = token.split('.');
      if (parts.length !== 3) return null;
      var b64 = parts[1].replace(/-/g, '+').replace(/_/g, '/');
      while (b64.length %% 4) b64 += '=';
      return JSON.parse(atob(b64));
    } catch (_) {
      return null;
    }
  }

  function scoreJwt(token) {
    var payload = decodeJwtPayload(token);
    if (!payload || typeof payload !== 'object') return -999;
    var now = Date.now();
    if (typeof payload.exp === 'number' && payload.exp * 1000 < now + 30000) {
      return -999;
    }
    var score = 1;
    if (payload.id || payload.userId || payload.user_id || payload.sub) score += 4;
    if (payload.email || payload.username) score += 3;
    if (typeof payload.exp === 'number') {
      score += 2;
      if (payload.exp * 1000 - now > 3600 * 1000) score += 3;
    }
    return score;
  }

  function extractBestJwtFromText(text) {
    if (!text || typeof text !== 'string') return '';
    var matches = text.match(JWT_RE);
    if (!matches || !matches.length) return '';
    var best = '';
    var bestScore = -100;
    for (var i = 0; i < matches.length; i++) {
      var candidate = matches[i];
      var s = scoreJwt(candidate);
      if (s > bestScore) {
        bestScore = s;
        best = candidate;
      }
    }
    return bestScore > 0 ? best : '';
  }

  function extractBearerFromAuthHeader(value) {
    if (!value || typeof value !== 'string') return '';
    var trimmed = value.trim();
    if (trimmed.toLowerCase().indexOf('bearer ') === 0) {
      return extractBestJwtFromText(trimmed.slice(7).trim());
    }
    return extractBestJwtFromText(trimmed);
  }

  function getActiveSession() {
    var s = safeGetValue(SESSION_KEY, null);
    if (!s || typeof s !== 'object' || !s.startedAt) return null;
    if (Date.now() - Number(s.startedAt) > SESSION_TTL_MS) {
      safeDeleteValue(SESSION_KEY);
      return null;
    }
    return s;
  }

  // ==================== Part 1: Sub2API Admin Page ====================
  if (!isRunwayHost) {
    try {
      pageWindow.__SUB2API_RUNWAY_HELPER__ = {
        version: HELPER_VERSION,
        ready: true
      };
    } catch (_) {}

    var broadcastReady = function () {
      try {
        window.postMessage(
          { type: 'sub2api_runway_helper_ready', version: HELPER_VERSION },
          window.location.origin
        );
      } catch (_) {}
    };

    broadcastReady();
    if (document.readyState === 'loading') {
      document.addEventListener('DOMContentLoaded', broadcastReady, { once: true });
    }
    window.addEventListener('load', broadcastReady, { once: true });

    window.addEventListener('message', function (event) {
      if (event.source !== window || event.origin !== window.location.origin) return;
      var data = event.data;
      if (!data || typeof data !== 'object') return;

      if (data.type === 'sub2api_runway_helper_ping') {
        broadcastReady();
        return;
      }

      if (data.type === 'sub2api_runway_helper_start') {
        var nonce = typeof data.nonce === 'string' && data.nonce ? data.nonce : String(Date.now());
        safeSetValue(SESSION_KEY, {
          nonce: nonce,
          origin: window.location.origin,
          startedAt: Date.now()
        });
        try {
          window.postMessage(
            { type: 'sub2api_runway_helper_armed', version: HELPER_VERSION, nonce: nonce },
            window.location.origin
          );
        } catch (_) {}
        return;
      }

      if (data.type === 'sub2api_runway_helper_cancel') {
        safeDeleteValue(SESSION_KEY);
      }
    });

    if (typeof GM_addValueChangeListener === 'function') {
      GM_addValueChangeListener(CAPTURE_KEY, function (_name, _oldValue, newValue) {
        if (!newValue || typeof newValue !== 'object') return;
        if (typeof newValue.token !== 'string' || !newValue.token) return;
        if (newValue.targetOrigin && newValue.targetOrigin !== window.location.origin) return;
        if (newValue.capturedAt && Date.now() - Number(newValue.capturedAt) > SESSION_TTL_MS) return;

        try {
          window.postMessage(
            {
              type: 'sub2api_runway_token',
              token: newValue.token,
              nonce: newValue.nonce || '',
              source: 'userscript',
              captureId: newValue.captureId || ''
            },
            window.location.origin
          );
        } catch (_) {}
      });
    }
    return;
  }

  // ==================== Part 2: Runway Official Page ====================
  function bootstrapSessionFromHash() {
    try {
      var hash = window.location.hash || '';
      if (hash.indexOf('sub2api_nonce=') === -1) return;
      var params = new URLSearchParams(hash.replace(/^#/, ''));
      var nonce = params.get('sub2api_nonce');
      var origin = params.get('sub2api_origin') || '';
      if (nonce) {
        safeSetValue(SESSION_KEY, {
          nonce: nonce,
          origin: origin,
          startedAt: Date.now()
        });
        params.delete('sub2api_nonce');
        params.delete('sub2api_origin');
        var nextHash = params.toString();
        var cleanUrl =
          window.location.pathname +
          window.location.search +
          (nextHash ? '#' + nextHash : '');
        window.history.replaceState(null, '', cleanUrl);
      }
    } catch (_) {}
  }

  bootstrapSessionFromHash();

  var lastSentToken = '';
  var toastDismissed = false;
  var toastEl = null;

  function ensureToast(state, detail) {
    if (toastDismissed) return;
    if (!document.body) return;
    if (!toastEl) {
      toastEl = document.createElement('div');
      toastEl.id = 'sub2api-runway-helper-toast';
      toastEl.style.cssText =
        'position:fixed;right:16px;bottom:16px;z-index:2147483647;max-width:360px;' +
        'font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;' +
        'font-size:12px;line-height:1.45;border-radius:12px;padding:10px 14px;' +
        'box-shadow:0 10px 25px rgba(0,0,0,0.22);display:flex;align-items:center;gap:10px;' +
        'transition:all .2s ease;';
      document.body.appendChild(toastEl);
    }

    var isDone = state === 'synced';
    toastEl.style.background = isDone ? '#065f46' : '#1e293b';
    toastEl.style.color = '#ffffff';
    toastEl.style.border = isDone ? '1px solid #10b981' : '1px solid #475569';

    toastEl.textContent = '';
    var textSpan = document.createElement('span');
    textSpan.textContent =
      detail ||
      (isDone
        ? '已自动同步 Runway Token 到 Sub2API，可切回后台确认保存'
        : 'Sub2API 自动同步等待中 · 请完成登录（支持 Google / Apple / 邮箱）');
    toastEl.appendChild(textSpan);

    if (isDone) {
      var resyncBtn = document.createElement('button');
      resyncBtn.type = 'button';
      resyncBtn.textContent = '重传';
      resyncBtn.style.cssText =
        'border:1px solid rgba(255,255,255,.35);background:rgba(255,255,255,.15);color:#fff;' +
        'border-radius:6px;padding:2px 8px;font-size:11px;cursor:pointer;white-space:nowrap;';
      resyncBtn.onclick = function () {
        var t = lastSentToken || scanStoragesForToken();
        if (t) {
          dispatchToken(t, true);
        }
      };
      toastEl.appendChild(resyncBtn);
    }

    var closeBtn = document.createElement('button');
    closeBtn.type = 'button';
    closeBtn.textContent = '✕';
    closeBtn.style.cssText =
      'border:none;background:transparent;color:rgba(255,255,255,.75);cursor:pointer;font-size:13px;padding:0 2px;';
    closeBtn.onclick = function () {
      toastDismissed = true;
      if (toastEl && toastEl.parentNode) toastEl.parentNode.removeChild(toastEl);
      toastEl = null;
    };
    toastEl.appendChild(closeBtn);
  }

  function dispatchToken(token, force) {
    if (!token) return;
    var session = getActiveSession();
    if (!session) return;
    if (!force && token === lastSentToken) return;
    if (scoreJwt(token) <= 0) return;

    lastSentToken = token;
    var captureId = Date.now() + '-' + Math.random().toString(36).slice(2, 8);
    safeSetValue(CAPTURE_KEY, {
      nonce: session.nonce || '',
      targetOrigin: session.origin || '',
      token: token,
      capturedAt: Date.now(),
      captureId: captureId
    });

    try {
      if (window.opener && !window.opener.closed) {
        window.opener.postMessage(
          {
            type: 'sub2api_runway_token',
            token: token,
            nonce: session.nonce || '',
            source: 'userscript',
            captureId: captureId
          },
          session.origin || '*'
        );
      }
    } catch (_) {}

    ensureToast('synced');
  }

  function inspectHeadersObj(headers) {
    if (!headers) return '';
    try {
      if (typeof headers.get === 'function') {
        var h = headers.get('authorization') || headers.get('Authorization');
        if (h) return extractBearerFromAuthHeader(h);
      } else if (Array.isArray(headers)) {
        for (var i = 0; i < headers.length; i++) {
          var pair = headers[i];
          if (pair && pair.length >= 2 && String(pair[0]).toLowerCase() === 'authorization') {
            var t = extractBearerFromAuthHeader(String(pair[1]));
            if (t) return t;
          }
        }
      } else if (typeof headers === 'object') {
        var keys = Object.keys(headers);
        for (var j = 0; j < keys.length; j++) {
          if (keys[j].toLowerCase() === 'authorization') {
            var t2 = extractBearerFromAuthHeader(String(headers[keys[j]]));
            if (t2) return t2;
          }
        }
      }
    } catch (_) {}
    return '';
  }

  // Hook 1: fetch (captures in-memory Authorization Bearer headers and login JSON tokens)
  try {
    var origFetch = pageWindow.fetch;
    if (typeof origFetch === 'function') {
      pageWindow.fetch = function (input, init) {
        try {
          var urlStr =
            typeof input === 'string'
              ? input
              : input && typeof input.url === 'string'
                ? input.url
                : '';
          var isRunwayReq = !urlStr || urlStr.indexOf('runwayml.com') !== -1 || urlStr.charAt(0) === '/';
          if (isRunwayReq && getActiveSession()) {
            var found =
              inspectHeadersObj(init && init.headers) ||
              (input && typeof input === 'object' ? inspectHeadersObj(input.headers) : '');
            if (found) {
              dispatchToken(found, false);
            }
          }
        } catch (_) {}

        var promise = origFetch.apply(this, arguments);
        try {
          var reqUrl =
            typeof input === 'string'
              ? input
              : input && typeof input.url === 'string'
                ? input.url
                : '';
          if (
            getActiveSession() &&
            reqUrl &&
            reqUrl.indexOf('runwayml.com') !== -1 &&
            /(login|session|auth|token|oauth|callback)/i.test(reqUrl)
          ) {
            promise.then(function (resp) {
              try {
                if (!resp || !resp.ok) return;
                var ct = (resp.headers && resp.headers.get && resp.headers.get('content-type')) || '';
                if (ct.indexOf('json') === -1) return;
                resp.clone().text().then(function (body) {
                  var bodyToken = extractBestJwtFromText(body);
                  if (bodyToken) dispatchToken(bodyToken, false);
                }).catch(function () {});
              } catch (_) {}
            }).catch(function () {});
          }
        } catch (_) {}
        return promise;
      };
    }
  } catch (_) {}

  // Hook 2: XMLHttpRequest.setRequestHeader
  try {
    var xhrProto = pageWindow.XMLHttpRequest && pageWindow.XMLHttpRequest.prototype;
    if (xhrProto && typeof xhrProto.setRequestHeader === 'function') {
      var origSetHeader = xhrProto.setRequestHeader;
      xhrProto.setRequestHeader = function (name, value) {
        try {
          if (typeof name === 'string' && name.toLowerCase() === 'authorization' && getActiveSession()) {
            var t = extractBearerFromAuthHeader(String(value || ''));
            if (t) dispatchToken(t, false);
          }
        } catch (_) {}
        return origSetHeader.apply(this, arguments);
      };
    }
  } catch (_) {}

  // Hook 3: Storage & Cookie fallback scan
  function scanStoragesForToken() {
    var best = '';
    var bestScore = -100;
    var checkText = function (raw) {
      var candidate = extractBestJwtFromText(raw);
      if (!candidate) return;
      var s = scoreJwt(candidate);
      if (s > bestScore) {
        bestScore = s;
        best = candidate;
      }
    };
    var walkStorage = function (st) {
      try {
        for (var i = 0; i < st.length; i++) {
          var k = st.key(i);
          if (k) checkText(st.getItem(k));
        }
      } catch (_) {}
    };
    walkStorage(window.localStorage);
    walkStorage(window.sessionStorage);
    try {
      checkText(document.cookie || '');
    } catch (_) {}
    return best;
  }

  function startRunwayWatcher() {
    if (!getActiveSession()) return;
    ensureToast(lastSentToken ? 'synced' : 'waiting');

    var tryScan = function () {
      if (!getActiveSession()) return;
      var t = scanStoragesForToken();
      if (t) {
        dispatchToken(t, false);
      }
    };

    tryScan();
    var ticks = 0;
    var timer = window.setInterval(function () {
      ticks += 1;
      if (!getActiveSession() || ticks > 300) {
        window.clearInterval(timer);
        return;
      }
      tryScan();
    }, 1500);
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', startRunwayWatcher, { once: true });
  } else {
    startRunwayWatcher();
  }
})();
`, runwayHelperScriptVersion, matchHeader, runwayHelperScriptVersion)
}
