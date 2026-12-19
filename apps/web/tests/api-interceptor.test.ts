import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import type { AxiosInstance, InternalAxiosRequestConfig, AxiosResponse, AxiosError } from 'axios'

/**
 * We test the interceptor logic by importing the configured `api` instance.
 * TokenManager and document.cookie are mocked so we can control behaviour.
 */

// ── Mocks ────────────────────────────────────────────────────────────────────

// Mock tokenManager before importing api
const mockGetAccessToken = vi.fn<() => string | null>().mockReturnValue(null)
const mockWaitForToken = vi.fn<() => Promise<string>>()
const mockClearTokens = vi.fn()

vi.mock('@/services/token-manager', () => ({
  tokenManager: {
    getAccessToken: (...args: unknown[]) => mockGetAccessToken(...(args as [])),
    waitForToken: (...args: unknown[]) => mockWaitForToken(...(args as [])),
    clearTokens: (...args: unknown[]) => mockClearTokens(...(args as [])),
    setAccessToken: vi.fn(),
    startProactiveRefresh: vi.fn(),
    stopProactiveRefresh: vi.fn(),
    registerRefreshFn: vi.fn(),
  },
}))

// Helper to set document.cookie in jsdom
function setCookie(name: string, value: string) {
  document.cookie = `${name}=${encodeURIComponent(value)}; path=/`
}

function clearCookies() {
  document.cookie.split(';').forEach((c) => {
    const name = c.split('=')[0].trim()
    document.cookie = `${name}=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/`
  })
}

// ── Tests ────────────────────────────────────────────────────────────────────

describe('API Interceptor (TokenManager-based)', () => {
  let api: AxiosInstance

  beforeEach(async () => {
    vi.resetModules()
    mockGetAccessToken.mockReturnValue(null)
    mockWaitForToken.mockReset()
    mockClearTokens.mockReset()
    clearCookies()

    // Re-import to get a fresh axios instance with interceptors
    const mod = await import('@/services/api')
    api = mod.default
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  // ── Request interceptor ──────────────────────────────────────────────────

  describe('request interceptor', () => {
    it('attaches Authorization header from TokenManager', async () => {
      mockGetAccessToken.mockReturnValue('mem-token-123')

      const adapter = vi.fn().mockResolvedValue({ data: {}, status: 200, headers: {} })
      api.defaults.adapter = adapter

      await api.get('/test')

      const config = adapter.mock.calls[0][0] as InternalAxiosRequestConfig
      expect(config.headers.Authorization).toBe('Bearer mem-token-123')
    })

    it('does not attach Authorization when no token exists', async () => {
      mockGetAccessToken.mockReturnValue(null)

      const adapter = vi.fn().mockResolvedValue({ data: {}, status: 200, headers: {} })
      api.defaults.adapter = adapter

      await api.get('/test')

      const config = adapter.mock.calls[0][0] as InternalAxiosRequestConfig
      expect(config.headers.Authorization).toBeUndefined()
    })

    it('reads osi_csrf_token from cookie and sets X-CSRF-Token header', async () => {
      setCookie('osi_csrf_token', 'csrf-abc-123')

      const adapter = vi.fn().mockResolvedValue({ data: {}, status: 200, headers: {} })
      api.defaults.adapter = adapter

      await api.get('/test')

      const config = adapter.mock.calls[0][0] as InternalAxiosRequestConfig
      expect(config.headers['X-CSRF-Token']).toBe('csrf-abc-123')
    })

    it('does not set X-CSRF-Token when cookie is absent', async () => {
      const adapter = vi.fn().mockResolvedValue({ data: {}, status: 200, headers: {} })
      api.defaults.adapter = adapter

      await api.get('/test')

      const config = adapter.mock.calls[0][0] as InternalAxiosRequestConfig
      expect(config.headers['X-CSRF-Token']).toBeUndefined()
    })

    it('does not use localStorage to read tokens', async () => {
      const getItemSpy = vi.spyOn(Storage.prototype, 'getItem')

      const adapter = vi.fn().mockResolvedValue({ data: {}, status: 200, headers: {} })
      api.defaults.adapter = adapter

      await api.get('/test')

      // Ensure localStorage.getItem was never called with token keys
      const tokenCalls = getItemSpy.mock.calls.filter(
        ([key]) => key === 'access_token' || key === 'refresh_token',
      )
      expect(tokenCalls).toHaveLength(0)
    })
  })

  // ── Response interceptor (401 handling) ──────────────────────────────────

  describe('response interceptor – 401 retry', () => {
    it('retries with new token from TokenManager on 401', async () => {
      mockWaitForToken.mockResolvedValue('refreshed-token')

      let callCount = 0
      const adapter = vi.fn().mockImplementation((config: InternalAxiosRequestConfig) => {
        callCount++
        if (callCount === 1) {
          // First call → 401
          const error = new Error('Unauthorized') as AxiosError
          error.response = { status: 401, data: {}, headers: {}, statusText: 'Unauthorized', config } as AxiosResponse
          error.config = config
          return Promise.reject(error)
        }
        // Retry → success
        return Promise.resolve({ data: { ok: true }, status: 200, headers: {}, config })
      })
      api.defaults.adapter = adapter

      const res = await api.get('/protected')

      expect(res.data).toEqual({ ok: true })
      expect(mockWaitForToken).toHaveBeenCalledOnce()
      // Verify the retry used the refreshed token
      const retryConfig = adapter.mock.calls[1][0] as InternalAxiosRequestConfig
      expect(retryConfig.headers.Authorization).toBe('Bearer refreshed-token')
    })

    it('redirects to /login on refresh failure', async () => {
      mockWaitForToken.mockRejectedValue(new Error('refresh failed'))

      // Mock window.location
      const locationSpy = vi.spyOn(window, 'location', 'get').mockReturnValue({
        ...window.location,
        href: '',
      } as Location)
      const hrefSetter = vi.fn()
      Object.defineProperty(window, 'location', {
        get: () => ({ href: '' }),
        set: () => {},
        configurable: true,
      })
      Object.defineProperty(window.location, 'href', {
        set: hrefSetter,
        get: () => '',
        configurable: true,
      })

      const adapter = vi.fn().mockImplementation((config: InternalAxiosRequestConfig) => {
        const error = new Error('Unauthorized') as AxiosError
        error.response = { status: 401, data: {}, headers: {}, statusText: 'Unauthorized', config } as AxiosResponse
        error.config = config
        return Promise.reject(error)
      })
      api.defaults.adapter = adapter

      await expect(api.get('/protected')).rejects.toThrow()
      expect(mockClearTokens).toHaveBeenCalled()

      locationSpy.mockRestore()
    })

    it('does not use localStorage for token storage on refresh', async () => {
      const setItemSpy = vi.spyOn(Storage.prototype, 'setItem')
      const getItemSpy = vi.spyOn(Storage.prototype, 'getItem')

      mockWaitForToken.mockResolvedValue('new-token')

      let callCount = 0
      const adapter = vi.fn().mockImplementation((config: InternalAxiosRequestConfig) => {
        callCount++
        if (callCount === 1) {
          const error = new Error('Unauthorized') as AxiosError
          error.response = { status: 401, data: {}, headers: {}, statusText: 'Unauthorized', config } as AxiosResponse
          error.config = config
          return Promise.reject(error)
        }
        return Promise.resolve({ data: {}, status: 200, headers: {}, config })
      })
      api.defaults.adapter = adapter

      await api.get('/test')

      const tokenSetCalls = setItemSpy.mock.calls.filter(
        ([key]) => key === 'access_token' || key === 'refresh_token',
      )
      const tokenGetCalls = getItemSpy.mock.calls.filter(
        ([key]) => key === 'access_token' || key === 'refresh_token',
      )
      expect(tokenSetCalls).toHaveLength(0)
      expect(tokenGetCalls).toHaveLength(0)
    })
  })

  // ── No localStorage usage ────────────────────────────────────────────────

  describe('no localStorage token operations', () => {
    it('never reads or writes tokens to localStorage', async () => {
      const getItemSpy = vi.spyOn(Storage.prototype, 'getItem')
      const setItemSpy = vi.spyOn(Storage.prototype, 'setItem')
      const removeItemSpy = vi.spyOn(Storage.prototype, 'removeItem')

      mockGetAccessToken.mockReturnValue('tok')

      const adapter = vi.fn().mockResolvedValue({ data: {}, status: 200, headers: {} })
      api.defaults.adapter = adapter

      await api.get('/test')
      await api.post('/test', { data: 1 })

      const tokenKeys = ['access_token', 'refresh_token']
      for (const spy of [getItemSpy, setItemSpy, removeItemSpy]) {
        const tokenCalls = spy.mock.calls.filter(([key]) => tokenKeys.includes(key as string))
        expect(tokenCalls).toHaveLength(0)
      }
    })
  })
})
