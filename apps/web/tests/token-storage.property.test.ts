/**
 * Feature: oauth-authentication, Property 10: Access Token 메모리 전용 저장
 *
 * For any login success state, `localStorage` and `sessionStorage` must NOT
 * contain an `access_token` key. The TokenManager stores tokens exclusively
 * in closure variables (memory), never in browser storage APIs.
 *
 * **Validates: Requirements 6.2**
 */
import { describe, it, expect, beforeEach, afterEach } from 'vitest'
import * as fc from 'fast-check'
import { tokenManager } from '@/services/token-manager'

describe('Property 10: Access Token 메모리 전용 저장', () => {
  beforeEach(() => {
    tokenManager.clearTokens()
    localStorage.clear()
    sessionStorage.clear()
  })

  afterEach(() => {
    tokenManager.clearTokens()
    localStorage.clear()
    sessionStorage.clear()
  })

  it('never stores access_token in localStorage or sessionStorage for any token string', () => {
    fc.assert(
      fc.property(
        fc.string({ minLength: 1, maxLength: 500 }),
        fc.integer({ min: 31, max: 7200 }),
        (token: string, expiresIn: number) => {
          // Clear state for each iteration
          tokenManager.clearTokens()
          localStorage.clear()
          sessionStorage.clear()

          // Simulate login success by setting the access token
          tokenManager.setAccessToken(token, expiresIn)

          // Verify the token IS stored in memory
          expect(tokenManager.getAccessToken()).toBe(token)

          // Verify localStorage does NOT contain any access_token key
          expect(localStorage.getItem('access_token')).toBeNull()

          // Verify sessionStorage does NOT contain any access_token key
          expect(sessionStorage.getItem('access_token')).toBeNull()

          // Also check that no key in storage contains the actual token value
          for (let i = 0; i < localStorage.length; i++) {
            const key = localStorage.key(i)!
            expect(localStorage.getItem(key)).not.toBe(token)
          }
          for (let i = 0; i < sessionStorage.length; i++) {
            const key = sessionStorage.key(i)!
            expect(sessionStorage.getItem(key)).not.toBe(token)
          }
        },
      ),
      { numRuns: 20 },
    )
  })
})
