/**
 * Feature: oauth-authentication, Property 23: 토큰 갱신 실패 시 큐 정리 및 리다이렉트
 *
 * For any token refresh failure, all queued requests must be rejected and
 * the user must be redirected to the login page.
 *
 * **Validates: Requirements 13.6**
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import * as fc from 'fast-check'
import type { InternalAxiosRequestConfig, AxiosResponse, AxiosError } from 'axios'

// ── Mocks ────────────────────────────────────────────────────────────────────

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

describe('Property 23: 토큰 갱신 실패 시 큐 정리 및 리다이렉트', () => {
  let originalLocation: Location

  beforeEach(() => {
    vi.resetModules()
    mockGetAccessToken.mockReturnValue('expired-token')
    mockWaitForToken.mockReset()
    mockClearTokens.mockReset()

    // Save and mock window.location.href
    originalLocation = window.location
    Object.defineProperty(window, 'location', {
      writable: true,
      value: { ...originalLocation, href: '' },
    })
  })

  afterEach(() => {
    Object.defineProperty(window, 'location', {
      writable: true,
      value: originalLocation,
    })
    vi.restoreAllMocks()
  })

  it('rejects all queued requests and redirects to /login on refresh failure', { timeout: 30_000 }, async () => {
    await fc.assert(
      fc.asyncProperty(
        // Generate arbitrary error messages for the refresh failure
        fc.stringMatching(/^[A-Za-z0-9 _-]{1,50}$/),
        // Generate arbitrary number of concurrent 401 requests
        fc.integer({ min: 1, max: 10 }),
        async (errorMsg: string, numRequests: number) => {
          vi.resetModules()
          mockGetAccessToken.mockReturnValue('expired-token')
          mockClearTokens.mockReset()

          // Refresh always fails
          mockWaitForToken.mockRejectedValue(new Error(errorMsg))

          // Reset location
          window.location.href = ''

          const mod = await import('@/services/api')
          const api = mod.default

          // Adapter always returns 401
          const adapter = vi.fn().mockImplementation((config: InternalAxiosRequestConfig) => {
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
          })
          api.defaults.adapter = adapter

          // Fire N concurrent requests that all get 401
          const promises = Array.from({ length: numRequests }, (_, i) =>
            api.get(`/resource-${i}`).catch((err: Error) => err),
          )

          const results = await Promise.all(promises)

          // All requests must be rejected (returned as Error instances)
          for (const result of results) {
            expect(result).toBeInstanceOf(Error)
          }

          // clearTokens must have been called
          expect(mockClearTokens).toHaveBeenCalled()

          // User must be redirected to /login
          expect(window.location.href).toBe('/login')
        },
      ),
      { numRuns: 20 },
    )
  })
})
