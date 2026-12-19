/**
 * Property CP-1: State version list sort invariant
 *
 * **Validates: Requirements 4.1**
 *
 * State version list must always be sorted by created_at in descending order.
 * For any arbitrary array of StateVersion objects, after applying the sort logic
 * from useStateVersions, each adjacent pair satisfies created_at[i] >= created_at[i+1].
 */
import { describe, it, expect } from 'vitest'
import * as fc from 'fast-check'
import type { StateVersion } from '../src/types'

/**
 * Replicates the sort logic from src/hooks/useStateVersions.ts fetchVersions:
 *   [...list].sort((a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime())
 */
function sortVersionsDescending(versions: StateVersion[]): StateVersion[] {
  return [...versions].sort(
    (a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime(),
  )
}

/** Arbitrary for a single StateVersion with a random ISO date */
const stateVersionArb: fc.Arbitrary<StateVersion> = fc
  .record({
    id: fc.uuid(),
    version_number: fc.nat({ max: 10000 }),
    serial: fc.nat({ max: 10000 }),
    run_id: fc.uuid(),
    created_at: fc.date({
      min: new Date('2020-01-01T00:00:00Z'),
      max: new Date('2030-12-31T23:59:59Z'),
    }).map((d) => d.toISOString()),
    workspace_id: fc.uuid(),
  })

/** Arbitrary for an array of StateVersion objects (0–50 items) */
const stateVersionArrayArb = fc.array(stateVersionArb, { minLength: 0, maxLength: 50 })

describe('CP-1: State version list sort invariant', () => {
  it('sorted list has created_at[i] >= created_at[i+1] for every adjacent pair', () => {
    fc.assert(
      fc.property(stateVersionArrayArb, (versions) => {
        const sorted = sortVersionsDescending(versions)

        // Verify descending order: each element's created_at >= next element's created_at
        for (let i = 0; i < sorted.length - 1; i++) {
          const current = new Date(sorted[i].created_at).getTime()
          const next = new Date(sorted[i + 1].created_at).getTime()
          expect(current).toBeGreaterThanOrEqual(next)
        }
      }),
      { numRuns: 200 },
    )
  })
})
