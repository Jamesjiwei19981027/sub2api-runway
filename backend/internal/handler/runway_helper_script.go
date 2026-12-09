package handler

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
)

const runwayHelperScriptVersion = "2.0.0"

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
// Userscript (.user.js) that runs in MAIN world (@inject-into page) to bypass Runway's strict-dynamic
// CSP, intercepts long-lived session JWTs from OIDC / API requests / storages / IndexedDB,
// caches them locally in GM storage, and relays or serves pull requests back to the Sub2API admin tab.
func ServeRunwayHelperUserScript(c *gin.Context) {
	origin := resolveHelperMatchOrigin(c)
	var matchLines []string
	matchLines = append(matchLines,
		"// @match        https://app.runwayml.com/*",
		"// @match        https://auth.runwayml.com/*",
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
// @description  在 Runway 官方页完成 Google / Apple / 邮箱登录后，在页面主世界拦截 OIDC / API 长效会话 Token（自动过滤 short_jwt）并无感回传至 Sub2API 后台，支持主动拉取，彻底免复制粘贴。
%s
// @grant        GM_setValue
// @grant        GM_getValue
// @grant        GM_deleteValue
// @grant        GM_addValueChangeListener
// @grant        unsafeWindow
// @inject-into  page
// @run-at       document-start
// ==/UserScript==

(function () {
  'use strict';

  var HELPER_VERSION = %q;
  var SESSION_KEY = 'sub2api_runway_login_session_v2';
  var CAPTURE_KEY = 'sub2api_runway_token_capture_v2';
  var LATEST_KEY = 'sub2api_runway_latest_token_v2';
  var SESSION_TTL_MS = 20 * 60 * 1000;
  var LATEST_TTL_MS = 12 * 60 * 60 * 1000;
  var JWT_RE = /eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}/g;
  var pageWindow = typeof unsafeWindow !== 'undefined' && unsafeWindow ? unsafeWindow : window;
  var host = (window.location.hostname || '').toLowerCase();
  var isRunwayHost = host === 'app.runwayml.com' || host === 'auth.runwayml.com' || host.endsWith('.runwayml.com');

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

  // Score candidate JWTs so long-lived Runway session ATs (~30 days, with id/email/exp)
  // always beat short-lived media tokens from /v1/short_jwt (~minutes).
  function scoreJwt(token, sourceBonus) {
    var payload = decodeJwtPayload(token);
    if (!payload || typeof payload !== 'object') return -999;
    var nowSec = Date.now() / 1000;
    var ttlSec = 0;
    if (typeof payload.exp === 'number') {
      ttlSec = payload.exp - nowSec;
      if (ttlSec < 60) {
        return -999;
      }
    }
    var score = 1 + (sourceBonus || 0);
    if (payload.id || payload.userId || payload.user_id || payload.sub) score += 6;
    if (payload.email || payload.username) score += 4;
    if (typeof payload.exp === 'number') {
      score += 2;
      if (ttlSec >= 86400) {
        score += 25;
      } else if (ttlSec >= 3600) {
        score += 10;
      } else if (ttlSec < 1800) {
        score -= 12;
      }
    }
    return score;
  }

  function extractBestJwtFromText(text, sourceBonus) {
    if (!text || typeof text !== 'string') return { token: '', score: -999 };
    var matches = text.match(JWT_RE);
    if (!matches || !matches.length) return { token: '', score: -999 };
    var best = '';
    var bestScore = -999;
    for (var i = 0; i < matches.length; i++) {
      var candidate = matches[i];
      var s = scoreJwt(candidate, sourceBonus);
      if (s > bestScore) {
        bestScore = s;
        best = candidate;
      }
    }
    return bestScore > 0 ? { token: best, score: bestScore } : { token: '', score: -999 };
  }

  function extractBearerFromAuthHeader(value, sourceBonus) {
    if (!value || typeof value !== 'string') return { token: '', score: -999 };
    var trimmed = value.trim();
    if (trimmed.toLowerCase().indexOf('bearer ') === 0) {
      return extractBestJwtFromText(trimmed.slice(7).trim(), sourceBonus);
    }
    return extractBestJwtFromText(trimmed, sourceBonus);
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

  function getLatestCachedToken() {
    var rec = safeGetValue(LATEST_KEY, null);
    if (!rec || typeof rec !== 'object' || typeof rec.token !== 'string' || !rec.token) return null;
    if (rec.capturedAt && Date.now() - Number(rec.capturedAt) > LATEST_TTL_MS) {
      safeDeleteValue(LATEST_KEY);
      return null;
    }
    if (scoreJwt(rec.token, 0) <= 0) {
      safeDeleteValue(LATEST_KEY);
      return null;
    }
    return rec;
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
      var latest = getLatestCachedToken();
      try {
        window.postMessage(
          {
            type: 'sub2api_runway_helper_ready',
            version: HELPER_VERSION,
            hasCachedToken: Boolean(latest),
            cachedEmail: latest && latest.email ? latest.email : '',
            cachedAt: latest && latest.capturedAt ? latest.capturedAt : 0
          },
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
      if (event.origin !== window.location.origin) return;
      if (event.source !== window && event.source !== pageWindow) return;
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
        var latestNow = getLatestCachedToken();
        try {
          window.postMessage(
            {
              type: 'sub2api_runway_helper_armed',
              version: HELPER_VERSION,
              nonce: nonce,
              hasCachedToken: Boolean(latestNow),
              cachedEmail: latestNow && latestNow.email ? latestNow.email : ''
            },
            window.location.origin
          );
        } catch (_) {}
        return;
      }

      if (data.type === 'sub2api_runway_helper_pull') {
        var cached = getLatestCachedToken();
        var pullNonce = typeof data.nonce === 'string' ? data.nonce : '';
        if (cached && cached.token) {
          try {
            window.postMessage(
              {
                type: 'sub2api_runway_token',
                token: cached.token,
                nonce: pullNonce,
                source: 'userscript',
                captureId: 'pull-' + Date.now()
              },
              window.location.origin
            );
          } catch (_) {}
        } else {
          try {
            window.postMessage(
              {
                type: 'sub2api_runway_helper_pull_empty',
                version: HELPER_VERSION
              },
              window.location.origin
            );
          } catch (_) {}
        }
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

  // ==================== Part 2: Runway Official Pages ====================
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

  var bestCapturedToken = '';
  var bestCapturedScore = -999;
  var lastSentToken = '';
  var toastDismissed = false;
  var toastEl = null;

  function ensureToast(state, detail) {
    if (toastDismissed) return;
    if (!document.body || host === 'auth.runwayml.com') return;
    if (!toastEl) {
      toastEl = document.createElement('div');
      toastEl.id = 'sub2api-runway-helper-toast';
      toastEl.style.cssText =
        'position:fixed;right:16px;bottom:16px;z-index:2147483647;max-width:390px;' +
        'font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;' +
        'font-size:12px;line-height:1.45;border-radius:12px;padding:10px 14px;' +
        'box-shadow:0 10px 25px rgba(0,0,0,0.22);display:flex;align-items:center;gap:10px;' +
        'transition:all .2s ease;';
      document.body.appendChild(toastEl);
    }

    var isDone = state === 'synced';
    var isCaptured = state === 'captured';
    toastEl.style.background = isDone ? '#065f46' : isCaptured ? '#0f766e' : '#1e293b';
    toastEl.style.color = '#ffffff';
    toastEl.style.border = isDone ? '1px solid #10b981' : isCaptured ? '1px solid #14b8a6' : '1px solid #475569';

    toastEl.textContent = '';
    var textSpan = document.createElement('span');
    textSpan.textContent =
      detail ||
      (isDone
        ? '已自动同步 Runway Token 到 Sub2API，可切回后台确认保存'
        : isCaptured
          ? 'Sub2API 助手已捕获当前 Runway 会话，点击右侧按钮可同步到后台'
          : 'Sub2API 自动同步等待中 · 登进工作台后将自动抓取 Token');
    toastEl.appendChild(textSpan);

    if (isDone || isCaptured) {
      var resyncBtn = document.createElement('button');
      resyncBtn.type = 'button';
      resyncBtn.textContent = isDone ? '重传' : '同步到后台';
      resyncBtn.style.cssText =
        'border:1px solid rgba(255,255,255,.35);background:rgba(255,255,255,.15);color:#fff;' +
        'border-radius:6px;padding:2px 8px;font-size:11px;cursor:pointer;white-space:nowrap;';
      resyncBtn.onclick = function () {
        var t = bestCapturedToken || lastSentToken || scanStoragesForToken().token;
        if (t) {
          pushTokenToSub2API(t, true);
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

  function pushTokenToSub2API(token, force) {
    if (!token) return;
    var session = getActiveSession();
    var captureId = Date.now() + '-' + Math.random().toString(36).slice(2, 8);
    var payload = decodeJwtPayload(token) || {};

    safeSetValue(LATEST_KEY, {
      token: token,
      email: typeof payload.email === 'string' ? payload.email : '',
      capturedAt: Date.now()
    });

    if (!session && !force) {
      ensureToast('captured');
      return;
    }

    if (!force && token === lastSentToken) return;
    lastSentToken = token;

    safeSetValue(CAPTURE_KEY, {
      nonce: session && session.nonce ? session.nonce : '',
      targetOrigin: session && session.origin ? session.origin : '',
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
            nonce: session && session.nonce ? session.nonce : '',
            source: 'userscript',
            captureId: captureId
          },
          session && session.origin ? session.origin : '*'
        );
      }
    } catch (_) {}

    ensureToast('synced');
  }

  function recordCandidate(candidateObj) {
    if (!candidateObj || !candidateObj.token || candidateObj.score <= 0) return;
    // Allow replacing with a strictly higher-scored token OR a brand-new equally strong token (e.g. account switch).
    if (
      candidateObj.token === bestCapturedToken &&
      candidateObj.score <= bestCapturedScore
    ) {
      if (getActiveSession() && bestCapturedToken !== lastSentToken) {
        pushTokenToSub2API(bestCapturedToken, false);
      }
      return;
    }
    if (candidateObj.score + 5 < bestCapturedScore) {
      return;
    }
    bestCapturedToken = candidateObj.token;
    bestCapturedScore = candidateObj.score;
    pushTokenToSub2API(bestCapturedToken, false);
  }

  function isShortJwtEndpoint(urlStr) {
    return typeof urlStr === 'string' && urlStr.toLowerCase().indexOf('short_jwt') !== -1;
  }

  function inspectHeadersObj(headers, sourceBonus) {
    if (!headers) return { token: '', score: -999 };
    try {
      if (typeof headers.get === 'function') {
        var h = headers.get('authorization') || headers.get('Authorization');
        if (h) return extractBearerFromAuthHeader(h, sourceBonus);
      } else if (Array.isArray(headers)) {
        for (var i = 0; i < headers.length; i++) {
          var pair = headers[i];
          if (pair && pair.length >= 2 && String(pair[0]).toLowerCase() === 'authorization') {
            var res = extractBearerFromAuthHeader(String(pair[1]), sourceBonus);
            if (res.token) return res;
          }
        }
      } else if (typeof headers === 'object') {
        var keys = Object.keys(headers);
        for (var j = 0; j < keys.length; j++) {
          if (keys[j].toLowerCase() === 'authorization') {
            var res2 = extractBearerFromAuthHeader(String(headers[keys[j]]), sourceBonus);
            if (res2.token) return res2;
          }
        }
      }
    } catch (_) {}
    return { token: '', score: -999 };
  }

  function inspectJsonTokenPayload(bodyText, sourceBonus) {
    if (!bodyText || typeof bodyText !== 'string') return;
    try {
      var parsed = JSON.parse(bodyText);
      if (parsed && typeof parsed === 'object') {
        var keys = ['access_token', 'token', 'accessToken', 'jwt'];
        for (var i = 0; i < keys.length; i++) {
          var v = parsed[keys[i]];
          if (typeof v === 'string' && v.length > 20) {
            recordCandidate(extractBestJwtFromText(v, sourceBonus + 8));
          }
        }
      }
    } catch (_) {}
    recordCandidate(extractBestJwtFromText(bodyText, sourceBonus));
  }

  // Hook 1: MAIN world fetch (captures Authorization: Bearer on api.runwayml.com and OIDC token exchange)
  try {
    var origFetch = pageWindow.fetch;
    if (typeof origFetch === 'function') {
      pageWindow.fetch = function (input, init) {
        var urlStr = '';
        try {
          urlStr =
            typeof input === 'string'
              ? input
              : input && typeof input.url === 'string'
                ? input.url
                : '';
          var isRunwayReq = !urlStr || urlStr.indexOf('runwayml.com') !== -1 || urlStr.charAt(0) === '/';
          if (isRunwayReq) {
            var bonus = urlStr.indexOf('api.runwayml.com') !== -1 ? 12 : 6;
            var foundInit = inspectHeadersObj(init && init.headers, bonus);
            if (foundInit.token) recordCandidate(foundInit);
            if (input && typeof input === 'object' && input.headers) {
              var foundReq = inspectHeadersObj(input.headers, bonus);
              if (foundReq.token) recordCandidate(foundReq);
            }
          }
        } catch (_) {}

        var promise = origFetch.apply(this, arguments);
        try {
          if (
            urlStr &&
            urlStr.indexOf('runwayml.com') !== -1 &&
            !isShortJwtEndpoint(urlStr) &&
            /(oidc\/token|\/v1\/login|\/login|\/session|\/auth|\/token|\/oauth)/i.test(urlStr)
          ) {
            promise.then(function (resp) {
              try {
                if (!resp || !resp.ok) return;
                var ct = (resp.headers && resp.headers.get && resp.headers.get('content-type')) || '';
                if (ct.indexOf('json') === -1) return;
                resp.clone().text().then(function (body) {
                  inspectJsonTokenPayload(body, 10);
                }).catch(function () {});
              } catch (_) {}
            }).catch(function () {});
          }
        } catch (_) {}
        return promise;
      };
    }
  } catch (_) {}

  // Hook 2: MAIN world XMLHttpRequest (request Authorization header + OIDC/login JSON response)
  try {
    var xhrProto = pageWindow.XMLHttpRequest && pageWindow.XMLHttpRequest.prototype;
    if (xhrProto) {
      if (typeof xhrProto.open === 'function') {
        var origOpen = xhrProto.open;
        xhrProto.open = function (_method, url) {
          try {
            this.__sub2api_url = typeof url === 'string' ? url : String(url || '');
          } catch (_) {}
          return origOpen.apply(this, arguments);
        };
      }
      if (typeof xhrProto.setRequestHeader === 'function') {
        var origSetHeader = xhrProto.setRequestHeader;
        xhrProto.setRequestHeader = function (name, value) {
          try {
            if (typeof name === 'string' && name.toLowerCase() === 'authorization') {
              var u = this.__sub2api_url || '';
              var bonus = u.indexOf('api.runwayml.com') !== -1 ? 12 : 6;
              recordCandidate(extractBearerFromAuthHeader(String(value || ''), bonus));
            }
          } catch (_) {}
          return origSetHeader.apply(this, arguments);
        };
      }
      if (typeof xhrProto.send === 'function') {
        var origSend = xhrProto.send;
        xhrProto.send = function () {
          try {
            var u = this.__sub2api_url || '';
            if (
              u.indexOf('runwayml.com') !== -1 &&
              !isShortJwtEndpoint(u) &&
              /(oidc\/token|\/v1\/login|\/session|\/auth|\/token)/i.test(u)
            ) {
              this.addEventListener('load', function () {
                try {
                  if (this.status >= 200 && this.status < 300 && typeof this.responseText === 'string') {
                    inspectJsonTokenPayload(this.responseText, 10);
                  }
                } catch (_) {}
              });
            }
          } catch (_) {}
          return origSend.apply(this, arguments);
        };
      }
    }
  } catch (_) {}

  // Hook 3: Storage.prototype.setItem (catches runtime OIDC client storage writes immediately)
  try {
    var storageProto = pageWindow.Storage && pageWindow.Storage.prototype;
    if (storageProto && typeof storageProto.setItem === 'function') {
      var origSetItem = storageProto.setItem;
      storageProto.setItem = function (_key, value) {
        try {
          if (typeof value === 'string' && value.indexOf('eyJ') !== -1) {
            recordCandidate(extractBestJwtFromText(value, 4));
          }
        } catch (_) {}
        return origSetItem.apply(this, arguments);
      };
    }
  } catch (_) {}

  // Hook 4: Storage, Cookie & IndexedDB fallback scan
  function scanStoragesForToken() {
    var best = { token: '', score: -999 };
    var checkText = function (raw) {
      var candidate = extractBestJwtFromText(raw, 2);
      if (candidate.token && candidate.score > best.score) {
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

  function scanIndexedDBForToken() {
    try {
      var idb = pageWindow.indexedDB;
      if (!idb || typeof idb.databases !== 'function') return;
      idb.databases().then(function (dbs) {
        if (!Array.isArray(dbs)) return;
        dbs.slice(0, 8).forEach(function (info) {
          if (!info || !info.name) return;
          try {
            var req = idb.open(info.name);
            req.onsuccess = function () {
              var db = req.result;
              try {
                var storeNames = Array.from(db.objectStoreNames || []);
                storeNames.slice(0, 8).forEach(function (storeName) {
                  try {
                    var tx = db.transaction(storeName, 'readonly');
                    var getAll = tx.objectStore(storeName).getAll();
                    getAll.onsuccess = function () {
                      try {
                        var serialized = JSON.stringify(getAll.result || []);
                        if (serialized && serialized.indexOf('eyJ') !== -1) {
                          recordCandidate(extractBestJwtFromText(serialized, 2));
                        }
                      } catch (_) {}
                    };
                  } catch (_) {}
                });
              } catch (_) {}
              try { db.close(); } catch (_) {}
            };
          } catch (_) {}
        });
      }).catch(function () {});
    } catch (_) {}
  }

  function startRunwayWatcher() {
    if (getActiveSession()) {
      ensureToast(lastSentToken ? 'synced' : 'waiting');
    }

    var tryScan = function () {
      var found = scanStoragesForToken();
      if (found.token) {
        recordCandidate(found);
      }
    };

    tryScan();
    scanIndexedDBForToken();

    var ticks = 0;
    var timer = window.setInterval(function () {
      ticks += 1;
      if (ticks > 300) {
        window.clearInterval(timer);
        return;
      }
      tryScan();
      if (ticks === 3 || ticks === 8) {
        scanIndexedDBForToken();
      }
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
