import axios from 'axios'

/**
 * TokenManager singleton — manages Access Token lifecycle in memory.
 *
 * - Access Token is stored in a closure variable (never in localStorage/sessionStorage).
 * - Proactive refresh is scheduled via setTimeout, 30 seconds before expiry.
 * - `isRefreshing` flag + shared Promise prevent duplicate refresh requests.
 * - `waitForToken()` lets callers await an in-flight refresh.
 *
 * Requirements: 6.2, 13.1, 13.4
 */

type RefreshFn = () => Promise<{ access_token: string; expires_in: number }>

let accessToken: string | null = null
let refreshTimerId: ReturnType<typeof setTimeout> | null = null
let isRefreshing = false
let refreshPromise: Promise<string> | null = null
let registeredRefreshFn: RefreshFn | null = null

const PROACTIVE_REFRESH_BUFFER_SECONDS = 30

function getAccessToken(): string | null {
  return accessToken
}

function setAccessToken(token: string, expiresIn: number): void {
  accessToken = token
  scheduleProactiveRefresh(expiresIn)
}

function clearTokens(): void {
  accessToken = null
  stopProactiveRefresh()
  isRefreshing = false
  refreshPromise = null
}

/**
 * Register the function that performs the actual token refresh HTTP call.
 * This decouples TokenManager from the specific API client / endpoint details.
 */
function registerRefreshFn(fn: RefreshFn): void {
  registeredRefreshFn = fn
}

/**
 * Schedule a proactive refresh `(expiresIn - 30)` seconds from now.
 * If expiresIn <= 30 the refresh fires immediately.
 */
function scheduleProactiveRefresh(expiresIn: number): void {
  stopProactiveRefresh()
  const delayMs = Math.max((expiresIn - PROACTIVE_REFRESH_BUFFER_SECONDS) * 1000, 0)
  refreshTimerId = setTimeout(() => {
    performRefresh().catch(() => {
      // Proactive refresh failed — tokens are already cleared inside performRefresh.
      // Swallow the error to avoid unhandled promise rejections.
    })
  }, delayMs)
}

function startProactiveRefresh(): void {
  // No-op if there is no token — the timer is set inside setAccessToken.
  // This method exists so external code can explicitly (re-)start the cycle
  // after, e.g., page-load token restoration.
  if (accessToken && !refreshTimerId) {
    // We don't know the remaining TTL here, so trigger an immediate refresh.
    performRefresh()
  }
}

function stopProactiveRefresh(): void {
  if (refreshTimerId !== null) {
    clearTimeout(refreshTimerId)
    refreshTimerId = null
  }
}

/**
 * Returns a Promise that resolves with the current (or soon-to-be-refreshed)
 * Access Token. If a refresh is already in flight, callers share the same Promise.
 */
function waitForToken(): Promise<string> {
  if (isRefreshing && refreshPromise) {
    return refreshPromise
  }
  if (accessToken) {
    return Promise.resolve(accessToken)
  }
  // No token and not refreshing — kick off a refresh.
  return performRefresh()
}

/**
 * Core refresh logic. Ensures only one refresh runs at a time.
 */
function performRefresh(): Promise<string> {
  if (isRefreshing && refreshPromise) {
    return refreshPromise
  }

  isRefreshing = true

  const doRefresh = async (): Promise<string> => {
    try {
      const refreshFn = registeredRefreshFn ?? defaultRefreshFn
      const data = await refreshFn()
      accessToken = data.access_token
      scheduleProactiveRefresh(data.expires_in)
      return data.access_token
    } catch (err) {
      clearTokens()
      throw err
    } finally {
      isRefreshing = false
      refreshPromise = null
    }
  }

  refreshPromise = doRefresh()
  return refreshPromise
}

/**
 * Default refresh function that calls the token refresh endpoint.
 * Uses `withCredentials: true` so the browser sends the HttpOnly refresh_token cookie.
 * Reads the CSRF token from the `csrf_token` cookie and sends it as `X-CSRF-Token`.
 */
async function defaultRefreshFn(): Promise<{ access_token: string; expires_in: number }> {
  const baseURL = import.meta.env.VITE_API_BASE_URL || '/api'
  const csrfToken = getCookie('osi_csrf_token')
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  if (csrfToken) {
    headers['X-CSRF-Token'] = csrfToken
  }
  const { data } = await axios.post(
    `${baseURL}/v1/auth/token/refresh`,
    {},
    { withCredentials: true, headers },
  )
  return { access_token: data.access_token, expires_in: data.expires_in }
}

function getCookie(name: string): string | null {
  const match = document.cookie.match(new RegExp(`(?:^|;\\s*)${name}=([^;]*)`))
  return match ? decodeURIComponent(match[1]) : null
}

/** Expose internal state for testing purposes only. */
function _getIsRefreshing(): boolean {
  return isRefreshing
}

function _getRefreshTimerId(): ReturnType<typeof setTimeout> | null {
  return refreshTimerId
}

export const tokenManager = {
  getAccessToken,
  setAccessToken,
  clearTokens,
  startProactiveRefresh,
  stopProactiveRefresh,
  waitForToken,
  registerRefreshFn,
  /** @internal test helpers */
  _getIsRefreshing,
  _getRefreshTimerId,
} as const

export type TokenManager = typeof tokenManager
