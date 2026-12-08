/**
 * Authentication Store
 * Manages user authentication state, login/logout, token refresh,
 * cross-tab sync, background/foreground session recovery, and token persistence.
 */

import { defineStore } from 'pinia'
import { ref, computed, readonly } from 'vue'
import { authAPI, isTotp2FARequired, passkeyAPI, type LoginResponse } from '@/api'
import { clearViewCache } from '@/utils/viewCache'
import type {
  User,
  LoginRequest,
  RegisterRequest,
  AuthResponse,
  ActionCaptchaRequestProof
} from '@/types'

const AUTH_TOKEN_KEY = 'auth_token'
const AUTH_USER_KEY = 'auth_user'
const REFRESH_TOKEN_KEY = 'refresh_token'
const TOKEN_EXPIRES_AT_KEY = 'token_expires_at' // 存储过期时间戳而非有效期
const PENDING_AUTH_SESSION_KEY = 'pending_auth_session'
const AUTO_REFRESH_INTERVAL = 60 * 1000 // 60 seconds for user data refresh
const TOKEN_REFRESH_BUFFER = 5 * 60 * 1000 // 5 minutes before expiry to refresh token proactively
const RESUME_USER_REFRESH_MIN_GAP_MS = 30 * 1000 // Throttle user profile re-fetch on tab resume

type PendingAuthTokenField = 'pending_auth_token' | 'pending_oauth_token'

interface PendingAuthSessionSummary {
  token: string
  token_field: PendingAuthTokenField
  provider: string
  redirect?: string
  adoption_required?: boolean
  suggested_display_name?: string
  suggested_avatar_url?: string
}

function normalizePendingAuthTokenField(value: unknown): PendingAuthTokenField {
  return value === 'pending_oauth_token' ? 'pending_oauth_token' : 'pending_auth_token'
}

function getPersistedPendingAuthSession(): PendingAuthSessionSummary | null {
  const raw = localStorage.getItem(PENDING_AUTH_SESSION_KEY)
  if (!raw) {
    return null
  }

  try {
    const parsed = JSON.parse(raw) as Partial<PendingAuthSessionSummary> | null
    const provider = typeof parsed?.provider === 'string' ? parsed.provider.trim() : ''
    if (!provider) {
      localStorage.removeItem(PENDING_AUTH_SESSION_KEY)
      return null
    }
    return {
      token: typeof parsed?.token === 'string' ? parsed.token : '',
      token_field: normalizePendingAuthTokenField(parsed?.token_field),
      provider,
      redirect: typeof parsed?.redirect === 'string' ? parsed.redirect : undefined,
      adoption_required: typeof parsed?.adoption_required === 'boolean' ? parsed.adoption_required : undefined,
      suggested_display_name: typeof parsed?.suggested_display_name === 'string' ? parsed.suggested_display_name : undefined,
      suggested_avatar_url: typeof parsed?.suggested_avatar_url === 'string' ? parsed.suggested_avatar_url : undefined
    }
  } catch {
    localStorage.removeItem(PENDING_AUTH_SESSION_KEY)
    return null
  }
}

function persistPendingAuthSession(session: PendingAuthSessionSummary): void {
  localStorage.setItem(PENDING_AUTH_SESSION_KEY, JSON.stringify(session))
}

function clearPendingAuthSessionStorage(): void {
  localStorage.removeItem(PENDING_AUTH_SESSION_KEY)
}

function isPageHidden(): boolean {
  return typeof document !== 'undefined' && document.visibilityState === 'hidden'
}

function isPermanentUnauthorizedError(error: unknown): boolean {
  if (!error || typeof error !== 'object') return false
  const err = error as { status?: number; code?: string }
  if (err.status !== 401) return false
  // Transient refresh unavailability or cross-tab session handoff should not force-clear auth.
  if (err.code === 'TOKEN_REFRESH_UNAVAILABLE' || err.code === 'AUTH_SESSION_CHANGED') {
    return false
  }
  return true
}

let activeLifecycleCleanup: (() => void) | null = null

export const useAuthStore = defineStore('auth', () => {
  // ==================== State ====================

  const user = ref<User | null>(null)
  const token = ref<string | null>(null)
  const refreshTokenValue = ref<string | null>(null)
  const tokenExpiresAt = ref<number | null>(null) // 过期时间戳（毫秒）
  const runMode = ref<'standard' | 'simple'>('standard')
  const pendingAuthSession = ref<PendingAuthSessionSummary | null>(null)
  let refreshIntervalId: ReturnType<typeof setInterval> | null = null
  let tokenRefreshTimeoutId: ReturnType<typeof setTimeout> | null = null
  let lifecycleBound = false
  let lastUserRefreshAt = 0
  let inFlightEnsureFresh: Promise<void> | null = null
  let inFlightTokenRefresh: Promise<void> | null = null

  // ==================== Computed ====================

  const isAuthenticated = computed(() => {
    return !!token.value && !!user.value
  })

  const isAdmin = computed(() => {
    return user.value?.role === 'admin'
  })

  const isSimpleMode = computed(() => runMode.value === 'simple')
  const hasPendingAuthSession = computed(() => pendingAuthSession.value !== null)

  // ==================== Storage & Lifecycle Sync ====================

  /**
   * Pull the latest persisted token/expiry/user from localStorage so this tab
   * never uses a stale rotated token after returning from background or after
   * a sibling tab refreshed the session.
   */
  function syncFromStorage(options?: { deferRefresh?: boolean }): void {
    const savedToken = localStorage.getItem(AUTH_TOKEN_KEY)
    const savedRefresh = localStorage.getItem(REFRESH_TOKEN_KEY)
    const savedExpiresAtRaw = localStorage.getItem(TOKEN_EXPIRES_AT_KEY)
    const savedUserRaw = localStorage.getItem(AUTH_USER_KEY)

    if (!savedToken) {
      if (token.value) {
        clearAuth({ preservePendingAuthSession: true, skipStorageRemoval: true })
      }
      return
    }

    const tokenChanged = savedToken !== token.value
    const refreshChanged = savedRefresh !== refreshTokenValue.value
    const parsedExpires = savedExpiresAtRaw ? parseInt(savedExpiresAtRaw, 10) : null
    const validExpires = parsedExpires !== null && Number.isFinite(parsedExpires) ? parsedExpires : null

    if (tokenChanged) {
      token.value = savedToken
    }
    if (refreshChanged) {
      refreshTokenValue.value = savedRefresh
    }
    if (validExpires !== null && validExpires !== tokenExpiresAt.value) {
      tokenExpiresAt.value = validExpires
      if (savedRefresh && !options?.deferRefresh) {
        scheduleTokenRefreshAt(validExpires)
      }
    }
    if (savedUserRaw) {
      try {
        const parsedUser = JSON.parse(savedUserRaw) as User
        if (!user.value || JSON.stringify(user.value) !== savedUserRaw) {
          user.value = parsedUser
        }
      } catch {
        // Ignore malformed user payload from concurrent tab write
      }
    }
  }

  /**
   * Ensure the current access token is fresh before resuming foreground work.
   * Safe to call concurrently; shares one in-flight promise.
   */
  async function ensureSessionFresh(): Promise<void> {
    if (inFlightEnsureFresh) {
      return inFlightEnsureFresh
    }

    const run = async (): Promise<void> => {
      syncFromStorage({ deferRefresh: true })
      if (!token.value) {
        return
      }

      const now = Date.now()
      const hasRefresh = !!refreshTokenValue.value
      const expiresAt = tokenExpiresAt.value

      // If browser throttled/froze timers while in background and token is expired or nearing expiry,
      // refresh proactively via the cross-tab coordinated refreshAuthTokens() lock first.
      if (hasRefresh && expiresAt !== null && expiresAt - now <= TOKEN_REFRESH_BUFFER) {
        await performTokenRefresh()
      } else if (hasRefresh && expiresAt !== null) {
        // Re-arm timer in case browser slept across the previous setTimeout deadline.
        scheduleTokenRefreshAt(expiresAt)
      }
    }

    const pending = run()
    inFlightEnsureFresh = pending
    try {
      await pending
    } finally {
      if (inFlightEnsureFresh === pending) {
        inFlightEnsureFresh = null
      }
    }
  }

  function handleStorageEvent(event: StorageEvent): void {
    if (
      event.key !== null &&
      event.key !== AUTH_TOKEN_KEY &&
      event.key !== REFRESH_TOKEN_KEY &&
      event.key !== TOKEN_EXPIRES_AT_KEY &&
      event.key !== AUTH_USER_KEY
    ) {
      return
    }
    syncFromStorage()
  }

  function handleSessionResume(): void {
    if (isPageHidden() || !token.value) {
      return
    }
    void ensureSessionFresh().then(() => {
      if (!token.value || isPageHidden()) return
      if (Date.now() - lastUserRefreshAt >= RESUME_USER_REFRESH_MIN_GAP_MS) {
        refreshUser().catch((error) => {
          console.error('Failed to refresh user on foreground resume:', error)
        })
      }
    })
  }

  function handlePageShow(event: PageTransitionEvent): void {
    if (event.persisted || !isPageHidden()) {
      handleSessionResume()
    }
  }

  function handleTokensRefreshed(): void {
    syncFromStorage()
  }

  function bindSessionLifecycleListeners(): void {
    if (lifecycleBound || typeof window === 'undefined' || typeof document === 'undefined') {
      return
    }
    // Tear down any listener bound by a previous Pinia store instance (e.g. HMR or tests).
    activeLifecycleCleanup?.()
    lifecycleBound = true
    window.addEventListener('storage', handleStorageEvent)
    window.addEventListener('auth-tokens-refreshed', handleTokensRefreshed)
    document.addEventListener('visibilitychange', handleSessionResume)
    window.addEventListener('pageshow', handlePageShow)
    window.addEventListener('online', handleSessionResume)
    activeLifecycleCleanup = unbindSessionLifecycleListeners
  }

  function unbindSessionLifecycleListeners(): void {
    if (!lifecycleBound || typeof window === 'undefined' || typeof document === 'undefined') {
      return
    }
    lifecycleBound = false
    window.removeEventListener('storage', handleStorageEvent)
    window.removeEventListener('auth-tokens-refreshed', handleTokensRefreshed)
    document.removeEventListener('visibilitychange', handleSessionResume)
    window.removeEventListener('pageshow', handlePageShow)
    window.removeEventListener('online', handleSessionResume)
    if (activeLifecycleCleanup === unbindSessionLifecycleListeners) {
      activeLifecycleCleanup = null
    }
  }

  // ==================== Actions ====================

  /**
   * Initialize auth state from localStorage
   * Call this on app startup to restore session
   * Also starts auto-refresh and immediately fetches latest user data
   */
  function checkAuth(): void {
    const savedToken = localStorage.getItem(AUTH_TOKEN_KEY)
    const savedUser = localStorage.getItem(AUTH_USER_KEY)
    const savedRefreshToken = localStorage.getItem(REFRESH_TOKEN_KEY)
    const savedExpiresAt = localStorage.getItem(TOKEN_EXPIRES_AT_KEY)
    pendingAuthSession.value = getPersistedPendingAuthSession()

    if (savedToken && savedUser) {
      try {
        token.value = savedToken
        user.value = JSON.parse(savedUser)
        refreshTokenValue.value = savedRefreshToken
        tokenExpiresAt.value = savedExpiresAt ? parseInt(savedExpiresAt, 10) : null

        bindSessionLifecycleListeners()

        // If the saved token is already near/past expiry and we have a refresh token,
        // refresh the token pair first before fetching /auth/me to prevent an avoidable 401 burst.
        const needsImmediateRefresh =
          !!savedRefreshToken &&
          tokenExpiresAt.value !== null &&
          tokenExpiresAt.value - Date.now() <= TOKEN_REFRESH_BUFFER

        if (needsImmediateRefresh) {
          void ensureSessionFresh().then(() => {
            if (token.value) {
              refreshUser().catch((error) => {
                console.error('Failed to refresh user on init:', error)
              })
            }
          })
        } else {
          // Immediately refresh user data from backend (async, don't block)
          refreshUser().catch((error) => {
            console.error('Failed to refresh user on init:', error)
          })

          // Start proactive token refresh if we have refresh token and expiry info
          // Note: use !== null to handle case when tokenExpiresAt.value is 0 (expired)
          if (savedRefreshToken && tokenExpiresAt.value !== null) {
            scheduleTokenRefreshAt(tokenExpiresAt.value)
          }
        }

        // Start auto-refresh interval for user data
        startAutoRefresh()
      } catch (error) {
        console.error('Failed to parse saved user data:', error)
        clearAuth({ preservePendingAuthSession: true })
      }
    }
  }

  /**
   * Start auto-refresh interval for user data
   * Refreshes user data every 60 seconds while the tab is visible
   */
  function startAutoRefresh(): void {
    // Clear existing interval if any
    stopAutoRefresh()

    refreshIntervalId = setInterval(() => {
      // Skip polling while tab is in the background; foreground resume will refresh cleanly.
      if (!token.value || isPageHidden()) {
        return
      }
      void ensureSessionFresh().then(() => {
        if (token.value && !isPageHidden()) {
          refreshUser().catch((error) => {
            console.error('Auto-refresh user failed:', error)
          })
        }
      })
    }, AUTO_REFRESH_INTERVAL)
  }

  /**
   * Stop auto-refresh interval
   */
  function stopAutoRefresh(): void {
    if (refreshIntervalId) {
      clearInterval(refreshIntervalId)
      refreshIntervalId = null
    }
  }

  /**
   * Schedule proactive token refresh before expiry (based on expiry timestamp)
   * @param expiresAtMs - Token expiry timestamp in milliseconds
   */
  function scheduleTokenRefreshAt(expiresAtMs: number): void {
    // Clear any existing timeout
    if (tokenRefreshTimeoutId) {
      clearTimeout(tokenRefreshTimeoutId)
      tokenRefreshTimeoutId = null
    }

    // Calculate remaining time until refresh (buffer time before expiry)
    const now = Date.now()
    const refreshInMs = Math.max(0, expiresAtMs - now - TOKEN_REFRESH_BUFFER)

    if (refreshInMs <= 0) {
      // Token is about to expire or already expired, refresh immediately
      void performTokenRefresh()
      return
    }

    tokenRefreshTimeoutId = setTimeout(() => {
      void performTokenRefresh()
    }, refreshInMs)
  }

  /**
   * Schedule proactive token refresh before expiry (based on expires_in seconds)
   * @param expiresInSeconds - Token expiry time in seconds from now
   */
  function scheduleTokenRefresh(expiresInSeconds: number): void {
    const expiresAtMs = Date.now() + expiresInSeconds * 1000
    tokenExpiresAt.value = expiresAtMs
    localStorage.setItem(TOKEN_EXPIRES_AT_KEY, String(expiresAtMs))
    scheduleTokenRefreshAt(expiresAtMs)
  }

  /**
   * Perform the actual token refresh (coordinated across tabs via authAPI.refreshToken -> refreshAuthTokens)
   */
  async function performTokenRefresh(): Promise<void> {
    if (!refreshTokenValue.value && !localStorage.getItem(REFRESH_TOKEN_KEY)) {
      return
    }
    if (inFlightTokenRefresh) {
      return inFlightTokenRefresh
    }

    const pending = (async () => {
      try {
        const response = await authAPI.refreshToken()

        // Update state
        token.value = response.access_token
        refreshTokenValue.value = response.refresh_token

        // Schedule next refresh (this also updates tokenExpiresAt and localStorage)
        scheduleTokenRefresh(response.expires_in)
      } catch (error) {
        console.error('Token refresh failed:', error)
        // Don't clear auth here - transient network drops when waking from background
        // should allow retry once connectivity settles; true 401 expiry is handled by client interceptor.
      }
    })()

    inFlightTokenRefresh = pending
    try {
      await pending
    } finally {
      if (inFlightTokenRefresh === pending) {
        inFlightTokenRefresh = null
      }
    }
  }

  /**
   * Stop token refresh timeout
   */
  function stopTokenRefresh(): void {
    if (tokenRefreshTimeoutId) {
      clearTimeout(tokenRefreshTimeoutId)
      tokenRefreshTimeoutId = null
    }
  }

  /**
   * User login
   * @param credentials - Login credentials (email and password)
   * @returns Promise resolving to the login response (may require 2FA)
   * @throws Error if login fails
   */
  async function login(credentials: LoginRequest): Promise<LoginResponse> {
    try {
      const response = await authAPI.login(credentials)

      // If 2FA is required, return the response without setting auth state
      if (isTotp2FARequired(response)) {
        return response
      }

      // Set auth state from the response
      setAuthFromResponse(response)

      return response
    } catch (error) {
      // Clear any partial state on error
      clearAuth({ preservePendingAuthSession: pendingAuthSession.value !== null })
      throw error
    }
  }

  /**
   * Complete login with 2FA code
   * @param tempToken - Temporary token from initial login
   * @param totpCode - 6-digit TOTP code
   * @returns Promise resolving to the authenticated user
   * @throws Error if 2FA verification fails
   */
  async function login2FA(tempToken: string, totpCode: string): Promise<User> {
    try {
      const response = await authAPI.login2FA({ temp_token: tempToken, totp_code: totpCode })
      setAuthFromResponse(response)
      return user.value!
    } catch (error) {
      clearAuth({ preservePendingAuthSession: pendingAuthSession.value !== null })
      throw error
    }
  }

  async function loginWithPasskey(proof?: ActionCaptchaRequestProof): Promise<User> {
    try {
      const response = await passkeyAPI.login(proof)
      setAuthFromResponse(response)
      return user.value!
    } catch (error) {
      clearAuth({ preservePendingAuthSession: pendingAuthSession.value !== null })
      throw error
    }
  }

  /**
   * Set auth state from an AuthResponse
   * Internal helper function
   */
  function setAuthFromResponse(response: AuthResponse): void {
    // Store token and user
    token.value = response.access_token

    // Store refresh token if present
    if (response.refresh_token) {
      refreshTokenValue.value = response.refresh_token
      localStorage.setItem(REFRESH_TOKEN_KEY, response.refresh_token)
    }

    // Extract run_mode if present
    if (response.user.run_mode) {
      runMode.value = response.user.run_mode
    }
    const { run_mode: _run_mode, ...userData } = response.user
    user.value = userData
    lastUserRefreshAt = Date.now()

    // Persist to localStorage
    localStorage.setItem(AUTH_TOKEN_KEY, response.access_token)
    localStorage.setItem(AUTH_USER_KEY, JSON.stringify(userData))
    clearPendingAuthSession()

    bindSessionLifecycleListeners()

    // Start auto-refresh interval for user data
    startAutoRefresh()

    // Start proactive token refresh if we have refresh token and expiry info
    // scheduleTokenRefresh will also store the expiry timestamp
    if (response.refresh_token && response.expires_in) {
      scheduleTokenRefresh(response.expires_in)
    }
  }

  /**
   * User registration
   * @param userData - Registration data (username, email, password)
   * @returns Promise resolving to the newly registered and authenticated user
   * @throws Error if registration fails
   */
  async function register(userData: RegisterRequest): Promise<User> {
    try {
      const response = await authAPI.register(userData)

      // Use the common helper to set auth state
      setAuthFromResponse(response)

      return user.value!
    } catch (error) {
      // Clear any partial state on error
      clearAuth({ preservePendingAuthSession: pendingAuthSession.value !== null })
      throw error
    }
  }

  /**
   * 直接设置 token（用于 OAuth/SSO 回调），并加载当前用户信息。
   * 会自动读取 localStorage 中已设置的 refresh_token 和 token_expires_in
   * @param newToken - 后端签发的 JWT access token
   */
  async function setToken(newToken: string): Promise<User> {
    // Clear any previous state first (avoid mixing sessions)
    // Note: Don't clear localStorage here as OAuth callback may have set refresh_token
    stopAutoRefresh()
    stopTokenRefresh()
    token.value = null
    user.value = null

    token.value = newToken
    localStorage.setItem(AUTH_TOKEN_KEY, newToken)

    // Read refresh token and expires_at from localStorage if set by OAuth callback
    const savedRefreshToken = localStorage.getItem(REFRESH_TOKEN_KEY)
    const savedExpiresAt = localStorage.getItem(TOKEN_EXPIRES_AT_KEY)

    if (savedRefreshToken) {
      refreshTokenValue.value = savedRefreshToken
    }
    if (savedExpiresAt) {
      tokenExpiresAt.value = parseInt(savedExpiresAt, 10)
    }

    try {
      const userData = await refreshUser()
      bindSessionLifecycleListeners()
      startAutoRefresh()

      // Start proactive token refresh if we have refresh token and expiry info
      // Note: use !== null to handle case when tokenExpiresAt.value is 0 (expired)
      if (savedRefreshToken && tokenExpiresAt.value !== null) {
        scheduleTokenRefreshAt(tokenExpiresAt.value)
      }

      clearPendingAuthSession()
      return userData
    } catch (error) {
      clearAuth({ preservePendingAuthSession: pendingAuthSession.value !== null })
      throw error
    }
  }

  function setPendingAuthSession(session: PendingAuthSessionSummary | null): void {
    pendingAuthSession.value = session

    if (session) {
      persistPendingAuthSession(session)
      return
    }

    clearPendingAuthSessionStorage()
  }

  function clearPendingAuthSession(): void {
    setPendingAuthSession(null)
  }

  /**
   * User logout
   * Clears all authentication state and persisted data
   */
  async function logout(): Promise<void> {
    try {
      // Call API logout (revokes refresh token on server)
      await authAPI.logout()
    } catch (err) {
      // 服务端吊销失败（网络/5xx/超时）不应阻止本地登出，否则用户点了退出仍处于登录态。
      console.warn('Logout API call failed, clearing local session anyway', err)
    } finally {
      // Always clear local state (tokens, user data, refresh timers)
      clearAuth()
    }
  }

  /**
   * Refresh current user data
   * Fetches latest user info from the server
   * @returns Promise resolving to the updated user
   * @throws Error if not authenticated or request fails
   */
  async function refreshUser(): Promise<User> {
    if (!token.value) {
      throw new Error('Not authenticated')
    }

    try {
      const response = await authAPI.getCurrentUser()
      if (response.data.run_mode) {
        runMode.value = response.data.run_mode
      }
      const { run_mode: _run_mode, ...userData } = response.data
      user.value = userData
      lastUserRefreshAt = Date.now()

      // Keep Pinia token aligned if the HTTP client refreshed the token transparently.
      const latestToken = localStorage.getItem(AUTH_TOKEN_KEY)
      if (latestToken && latestToken !== token.value) {
        token.value = latestToken
      }
      const latestRefresh = localStorage.getItem(REFRESH_TOKEN_KEY)
      if (latestRefresh && latestRefresh !== refreshTokenValue.value) {
        refreshTokenValue.value = latestRefresh
      }
      const latestExpires = localStorage.getItem(TOKEN_EXPIRES_AT_KEY)
      if (latestExpires) {
        const parsed = parseInt(latestExpires, 10)
        if (Number.isFinite(parsed) && parsed !== tokenExpiresAt.value) {
          tokenExpiresAt.value = parsed
          if (refreshTokenValue.value) {
            scheduleTokenRefreshAt(parsed)
          }
        }
      }

      // Update localStorage
      localStorage.setItem(AUTH_USER_KEY, JSON.stringify(userData))

      return userData
    } catch (error) {
      // Only clear auth state on confirmed permanent 401 (never on transient network / refresh handoff).
      if (isPermanentUnauthorizedError(error)) {
        clearAuth({ preservePendingAuthSession: pendingAuthSession.value !== null })
      }
      throw error
    }
  }

  /**
   * Clear all authentication state
   * Internal helper function
   */
  function clearAuth(options?: {
    preservePendingAuthSession?: boolean
    skipStorageRemoval?: boolean
  }): void {
    // Stop auto-refresh
    stopAutoRefresh()
    // Stop token refresh
    stopTokenRefresh()
    // Remove lifecycle listeners
    unbindSessionLifecycleListeners()
    // Clear user-scoped view cache to avoid cross-account leakage
    clearViewCache()

    token.value = null
    refreshTokenValue.value = null
    tokenExpiresAt.value = null
    user.value = null
    lastUserRefreshAt = 0

    if (!options?.skipStorageRemoval) {
      localStorage.removeItem(AUTH_TOKEN_KEY)
      localStorage.removeItem(AUTH_USER_KEY)
      localStorage.removeItem(REFRESH_TOKEN_KEY)
      localStorage.removeItem(TOKEN_EXPIRES_AT_KEY)
    }

    if (options?.preservePendingAuthSession) {
      pendingAuthSession.value = getPersistedPendingAuthSession()
      return
    }

    pendingAuthSession.value = null
    clearPendingAuthSessionStorage()
  }

  // ==================== Return Store API ====================

  return {
    // State
    user,
    token,
    runMode: readonly(runMode),
    pendingAuthSession: readonly(pendingAuthSession),

    // Computed
    isAuthenticated,
    isAdmin,
    isSimpleMode,
    hasPendingAuthSession,

    // Actions
    login,
    loginWithPasskey,
    login2FA,
    register,
    setToken,
    logout,
    checkAuth,
    refreshUser,
    ensureSessionFresh,
    setPendingAuthSession,
    clearPendingAuthSession
  }
})
