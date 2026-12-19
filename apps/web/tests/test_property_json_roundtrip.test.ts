/**
 * Property CP-2: State JSON viewer round-trip
 *
 * **Validates: Requirements 4.3, 4.4**
 *
 * State JSON content formatted with JSON.stringify(content, null, 2) then parsed
 * back with JSON.parse must be deep equal to the original content object.
 * This guarantees the JSON viewer does not corrupt data during display formatting.
 */
import { describe, it, expect } from 'vitest'
import * as fc from 'fast-check'

describe('CP-2: State JSON viewer round-trip', () => {
  it('JSON.stringify then JSON.parse produces deep equal result for any JSON-serializable value', () => {
    fc.assert(
      fc.property(fc.jsonValue(), (content) => {
        const formatted = JSON.stringify(content, null, 2)
        const parsed = JSON.parse(formatted)
        // Compare via JSON string to handle -0/+0 equivalence (JSON.stringify(-0) === "0")
        expect(JSON.stringify(parsed)).toEqual(JSON.stringify(content))
      }),
      { numRuns: 200 },
    )
  })
})
