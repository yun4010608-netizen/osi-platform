/**
 * Feature: oauth-authentication, Property 22: 동시 요청 큐잉 및 중복 갱신 방지
 *
 * For any N concurrent API requests occurring during a token refresh,
 * the actual refresh request must be executed exactly once, and all N
 * requests must be retried with the new Access Token.
 *
 * **Validates: Requirements 13.3, 13.4**
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import * as fc from 'fast-check'
import { tokenManager } from '@/services/token-manager'

describe('Property 22: 동시 요청 큐잉 및 중복 갱신 방지', () => {
  beforeEach(() => {
    tokenManager.clearTokens()
  })

  afterEach(() => {
    tokenManager.clearTokens()
    vi.restoreAllMocks()
  })

  it('executes refresh exactly once and resolves all N concurrent waitForToken calls with the new token', async () => {
    await fc.assert(
      fc.asyncProperty(
        fc.integer({ min: 2, max: 20 }),
        async (n: number) => {
          // Reset state for each iteration
          tokenManager.clearTokens()

          let resolveRefresh!: (v: { access_token: string; expires_in: number }) => void
          let refreshCallCount = 0

          const mockRefresh = () => {
            refreshCallCount++
            return new Promise<{ access_token: string; expires_in: number }>((resolve) => {
              resolveRefresh = resolve
            })
          }

          tokenManager.registerRefreshFn(mockRefresh)

          // No token set — all waitForToken() calls should trigger/share a refresh
          const promises: Promise<string>[] = []
          for (let i = 0; i < n; i++) {
            promises.push(tokenManager.waitForToken())
          }

          // The refresh function must have been called exactly once
          expect(refreshCallCount).toBe(1)

          // Resolve the single refresh
          const newToken = `new-access-token-${n}`
          resolveRefresh({ access_token: newToken, expires_in: 300 })

          // All N promises must resolve with the same new token
          const results = await Promise.all(promises)
          expect(results).toHaveLength(n)
          for (const result of results) {
            expect(result).toBe(newToken)
          }

          // Confirm the refresh function was called exactly once total
          expect(refreshCallCount).toBe(1)
        },
      ),
      { numRuns: 20 },
    )
  })
})
