/**
 * Feature: oauth-authentication, Property 21: 401 인터셉터 자동 재시도
 *
 * For any API request that receives an HTTP 401 response, the interceptor
 * must refresh the token and automatically retry the original request with
 * the new Access Token.
 *
 * **Validates: Requirements 13.2**
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import * as fc from 'fast-check'
import type { InternalAxiosRequestConfig, AxiosResponse, AxiosError, AxiosInstance } from 'axios'

// ── Mocks ────────────────────────────────────────────────────────────────────

let currentAccessToken: string | null = 'expired-token'

const mockGetAccessToken = vi.fn<() => string | null>(() => currentAccessToken)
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

describe('Property 21: 401 인터셉터 자동 재시도', () => {
  let api: AxiosInstance

  beforeEach(async () => {
    vi.resetModules()
    currentAccessToken = 'expired-token'
    mockWaitForToken.mockReset()
    mockClearTokens.mockReset()

    const mod = await import('@/services/api')
    api = mod.default
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('retries the original request with the new token after 401 + refresh', async () => {
    await fc.assert(
      fc.asyncProperty(
        // Generate arbitrary API paths
        fc.constantFrom('/users', '/projects', '/settings', '/teams', '/workspaces', '/auth/me'),
        // Generate arbitrary new tokens
        fc.stringMatching(/^[A-Za-z0-9._-]{8,64}$/),
        async (apiPath: string, newToken: string) => {
          // Reset state for each property run
          currentAccessToken = 'expired-token'

          // When waitForToken is called (during refresh), it resolves with the new
          // token AND updates the in-memory token so subsequent getAccessToken()
          // calls (e.g. from the request interceptor on retry) return the new token.
          mockWaitForToken.mockImplementation(async () => {
            currentAccessToken = newToken
            return newToken
          })

          let callCount = 0
          const adapter = vi.fn().mockImplementation((config: InternalAxiosRequestConfig) => {
            callCount++
            if (callCount === 1) {
              // First call → 401
              const error = new Error('Unauthorized') as AxiosError
              error.response = {
                status: 401,
                data: {},
                headers: {},
                statusText: 'Unauthorized',
                config,
              } as AxiosResponse
              error.config = config
              return Promise.reject(error)
            }
            // Retry → success
            return Promise.resolve({
              data: { retried: true, path: apiPath },
              status: 200,
              headers: {},
              config,
            })
          })
          api.defaults.adapter = adapter

          const res = await api.get(apiPath)

          // The request must have been retried (2 adapter calls)
          expect(callCount).toBe(2)

          // The retry must carry the new token in Authorization header
          const retryConfig = adapter.mock.calls[1][0] as InternalAxiosRequestConfig
          expect(retryConfig.headers.Authorization).toBe(`Bearer ${newToken}`)

          // The response must be the successful retry
          expect(res.data).toEqual({ retried: true, path: apiPath })
          expect(res.status).toBe(200)
        },
      ),
      { numRuns: 20 },
    )
  })
})
