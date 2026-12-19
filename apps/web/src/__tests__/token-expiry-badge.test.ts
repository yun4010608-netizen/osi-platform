import { describe, test, expect } from 'vitest'
import fc from 'fast-check'
import { isExpiringBadge } from '@/utils/token-expiry'

/**
 * Feature: api-token-auth
 * Property 14: 만료 임박 Badge 로직
 *
 * expires_at이 현재로부터 7일 이내이면 경고 Badge 표시,
 * 7일 초과이면 미표시 검증.
 *
 * **Validates: Requirements 7.7**
 */
describe('Property 14: 만료 임박 Badge 로직', () => {
  test('expires_at이 현재로부터 7일 이내이면 경고 Badge 표시, 7일 초과이면 미표시', () => {
    fc.assert(
      fc.property(
        fc.date({ min: new Date('2020-01-01'), max: new Date('2030-12-31') }),
        fc.date({ min: new Date('2020-01-01'), max: new Date('2030-12-31') }),
        (now, expiresAt) => {
          const diffMs = expiresAt.getTime() - now.getTime()
          const diffDays = diffMs / (1000 * 60 * 60 * 24)
          const result = isExpiringBadge(expiresAt, now)

          if (diffDays > 0 && diffDays <= 7) {
            // 만료 임박: Badge 표시
            expect(result).toBe(true)
          } else if (diffDays > 7) {
            // 7일 초과: Badge 미표시
            expect(result).toBe(false)
          }
          // diffDays <= 0 (이미 만료)인 경우 Badge 미표시
          if (diffDays <= 0) {
            expect(result).toBe(false)
          }
        },
      ),
      { numRuns: 100 },
    )
  })
})
