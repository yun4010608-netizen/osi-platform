/**
 * Feature: oauth-authentication, Property 7: 이메일/도메인 형식 검증 (Frontend)
 *
 * For any string, the validation function must accept only valid email
 * formats (user@domain.tld) or domain formats (@domain.tld) and reject
 * everything else.
 *
 * **Validates: Requirements 4.6**
 */
import { describe, it, expect } from 'vitest'
import * as fc from 'fast-check'
import { validateEmailFormat } from '@/utils/auth-validation'

/** Arbitrary for valid email addresses */
const validEmailArb = fc
  .tuple(
    fc.stringMatching(/^[a-zA-Z0-9][a-zA-Z0-9._%+-]{0,9}$/),
    fc.stringMatching(/^[a-zA-Z0-9][a-zA-Z0-9.-]{0,7}$/),
    fc.stringMatching(/^[a-zA-Z]{2,4}$/),
  )
  .map(([user, domain, tld]) => `${user}@${domain}.${tld}`)

/** Arbitrary for valid domain entries */
const validDomainArb = fc
  .tuple(
    fc.stringMatching(/^[a-zA-Z0-9][a-zA-Z0-9.-]{0,7}$/),
    fc.stringMatching(/^[a-zA-Z]{2,4}$/),
  )
  .map(([domain, tld]) => `@${domain}.${tld}`)

/** Arbitrary for clearly invalid entries */
const invalidEntryArb = fc.oneof(
  fc.constant(''),
  fc.constant('   '),
  fc.constant('noatsign'),
  fc.constant('@'),
  fc.constant('@@double.com'),
  fc.constant('user@'),
  fc.constant('@.com'),
  fc.constant('user@domain'),
  fc.constant('user@domain.x'),
  fc.stringMatching(/^[^@\s]{1,5}$/).filter(s => !s.includes('@')),
)

describe('Property 7: 이메일/도메인 형식 검증 (Frontend)', () => {
  it('accepts valid email formats', () => {
    fc.assert(
      fc.property(validEmailArb, (email: string) => {
        expect(validateEmailFormat(email)).toBe(true)
      }),
      { numRuns: 20 },
    )
  })

  it('accepts valid domain formats', () => {
    fc.assert(
      fc.property(validDomainArb, (domain: string) => {
        expect(validateEmailFormat(domain)).toBe(true)
      }),
      { numRuns: 20 },
    )
  })

  it('rejects invalid entries', () => {
    fc.assert(
      fc.property(invalidEntryArb, (entry: string) => {
        expect(validateEmailFormat(entry)).toBe(false)
      }),
      { numRuns: 20 },
    )
  })

  it('rejects empty strings and whitespace-only strings', () => {
    expect(validateEmailFormat('')).toBe(false)
    expect(validateEmailFormat('   ')).toBe(false)
    expect(validateEmailFormat('\t')).toBe(false)
  })
})
