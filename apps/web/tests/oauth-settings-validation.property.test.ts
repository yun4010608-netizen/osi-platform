/**
 * Feature: oauth-authentication, Property 2: OAuth 설정 유효성 검증
 *
 * For any GoogleOAuthConfig where `enabled` is `true` and `client_id` or
 * `client_secret` is an empty string, the validation function must reject
 * the configuration.
 *
 * **Validates: Requirements 1.4**
 */
import { describe, it, expect } from 'vitest'
import * as fc from 'fast-check'
import { validateOAuthSettings } from '@/utils/auth-validation'

describe('Property 2: OAuth 설정 유효성 검증', () => {
  it('rejects enabled config when client_id is empty', () => {
    fc.assert(
      fc.property(
        fc.string({ minLength: 1 }),
        (clientSecret: string) => {
          const result = validateOAuthSettings({
            enabled: true,
            client_id: '',
            client_secret: clientSecret,
          })
          expect(result).toBe(false)
        },
      ),
      { numRuns: 20 },
    )
  })

  it('rejects enabled config when client_secret is empty', () => {
    fc.assert(
      fc.property(
        fc.string({ minLength: 1 }),
        (clientId: string) => {
          const result = validateOAuthSettings({
            enabled: true,
            client_id: clientId,
            client_secret: '',
          })
          expect(result).toBe(false)
        },
      ),
      { numRuns: 20 },
    )
  })

  it('rejects enabled config when both client_id and client_secret are empty', () => {
    const result = validateOAuthSettings({
      enabled: true,
      client_id: '',
      client_secret: '',
    })
    expect(result).toBe(false)
  })

  it('accepts enabled config when both client_id and client_secret are non-empty', () => {
    fc.assert(
      fc.property(
        fc.string({ minLength: 1 }).filter(s => s.trim().length > 0),
        fc.string({ minLength: 1 }).filter(s => s.trim().length > 0),
        (clientId: string, clientSecret: string) => {
          const result = validateOAuthSettings({
            enabled: true,
            client_id: clientId,
            client_secret: clientSecret,
          })
          expect(result).toBe(true)
        },
      ),
      { numRuns: 20 },
    )
  })

  it('always accepts disabled config regardless of client_id/client_secret', () => {
    fc.assert(
      fc.property(
        fc.string(),
        fc.string(),
        (clientId: string, clientSecret: string) => {
          const result = validateOAuthSettings({
            enabled: false,
            client_id: clientId,
            client_secret: clientSecret,
          })
          expect(result).toBe(true)
        },
      ),
      { numRuns: 20 },
    )
  })
})
