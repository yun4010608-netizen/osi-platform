/**
 * Feature: oauth-authentication, Property 6: 이메일 화이트리스트 검증 (Frontend)
 *
 * For any email address and non-empty whitelist, the email is allowed if it
 * exactly matches an entry or its domain matches a @domain entry. An empty
 * whitelist allows all emails.
 *
 * **Validates: Requirements 4.3, 4.4, 4.5**
 */
import { describe, it, expect } from 'vitest'
import * as fc from 'fast-check'
import { validateEmailWhitelist } from '@/utils/auth-validation'

/** Arbitrary for valid email addresses */
const emailArb = fc
  .tuple(
    fc.stringMatching(/^[a-z][a-z0-9]{0,9}$/),
    fc.stringMatching(/^[a-z][a-z0-9]{0,7}$/),
    fc.stringMatching(/^[a-z]{2,4}$/),
  )
  .map(([user, domain, tld]) => `${user}@${domain}.${tld}`)

/** Arbitrary for domain entries like @domain.tld */
const domainEntryArb = fc
  .tuple(
    fc.stringMatching(/^[a-z][a-z0-9]{0,7}$/),
    fc.stringMatching(/^[a-z]{2,4}$/),
  )
  .map(([domain, tld]) => `@${domain}.${tld}`)

describe('Property 6: 이메일 화이트리스트 검증 (Frontend)', () => {
  it('allows all emails when whitelist is empty', () => {
    fc.assert(
      fc.property(emailArb, (email: string) => {
        expect(validateEmailWhitelist(email, [])).toBe(true)
      }),
      { numRuns: 20 },
    )
  })

  it('allows email that exactly matches a whitelist entry', () => {
    fc.assert(
      fc.property(emailArb, (email: string) => {
        const whitelist = [email]
        expect(validateEmailWhitelist(email, whitelist)).toBe(true)
      }),
      { numRuns: 20 },
    )
  })

  it('allows email whose domain matches a @domain whitelist entry', () => {
    fc.assert(
      fc.property(
        fc.stringMatching(/^[a-z][a-z0-9]{0,9}$/),
        domainEntryArb,
        (user: string, domainEntry: string) => {
          const email = `${user}${domainEntry}`
          expect(validateEmailWhitelist(email, [domainEntry])).toBe(true)
        },
      ),
      { numRuns: 20 },
    )
  })

  it('rejects email not in whitelist (different domain, different email)', () => {
    fc.assert(
      fc.property(
        fc.stringMatching(/^[a-z][a-z0-9]{0,5}$/),
        (user: string) => {
          const email = `${user}@other.org`
          const whitelist = ['@company.com', 'admin@specific.net']
          expect(validateEmailWhitelist(email, whitelist)).toBe(false)
        },
      ),
      { numRuns: 20 },
    )
  })

  it('matching is case-insensitive', () => {
    fc.assert(
      fc.property(emailArb, (email: string) => {
        const upper = email.toUpperCase()
        const whitelist = [email.toLowerCase()]
        expect(validateEmailWhitelist(upper, whitelist)).toBe(true)
      }),
      { numRuns: 20 },
    )
  })
})
