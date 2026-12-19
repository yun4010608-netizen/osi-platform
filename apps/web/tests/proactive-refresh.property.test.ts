/**
 * Feature: oauth-authentication, Property 20: 선제적 토큰 갱신 타이밍
 *
 * For any Access Token, TokenManager must schedule a refresh timer at
 * (expiresIn - 30) * 1000 milliseconds. That is, given an `expiresIn` value
 * the refresh must be triggered after exactly `(expiresIn - 30) * 1000` ms.
 *
 * **Validates: Requirements 13.1**
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import * as fc from 'fast-check'
import { tokenManager } from '@/services/token-manager'

describe('Property 20: 선제적 토큰 갱신 타이밍', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    tokenManager.clearTokens()
  })

  afterEach(() => {
    tokenManager.clearTokens()
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('triggers refresh at exactly (expiresIn - 30) * 1000 ms for any expiresIn in [31..3600]', () => {
    fc.assert(
      fc.property(
        fc.integer({ min: 31, max: 3600 }),
        (expiresIn: number) => {
          // Reset state for each iteration
          tokenManager.clearTokens()
          vi.clearAllTimers()

          const mockRefresh = vi.fn().mockResolvedValue({
            access_token: 'refreshed-token',
            expires_in: 300,
          })
          tokenManager.registerRefreshFn(mockRefresh)

          // Set token which schedules proactive refresh
          tokenManager.setAccessToken('test-token', expiresIn)

          const expectedDelayMs = (expiresIn - 30) * 1000

          // Advance to 1ms before the expected delay — refresh must NOT have fired
          vi.advanceTimersByTime(expectedDelayMs - 1)
          expect(mockRefresh).not.toHaveBeenCalled()

          // Advance the remaining 1ms — refresh MUST fire
          vi.advanceTimersByTime(1)
          expect(mockRefresh).toHaveBeenCalledOnce()
        },
      ),
      { numRuns: 20 },
    )
  })
})
