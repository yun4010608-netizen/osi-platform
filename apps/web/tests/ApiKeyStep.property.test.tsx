/**
 * Property 9: API Key 검증 후 조직 목록 표시
 *
 * **Validates: Requirements 6.3**
 *
 * For any valid TFC API Key validation success response containing a list of organizations,
 * the Migration UI shall display all organization names and enable proceeding to Step 2.
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor, cleanup } from '@testing-library/react'
import * as fc from 'fast-check'
import { ApiKeyStep } from '../src/components/migration/ApiKeyStep'

/* ── mock migration API ──────────────────────────────── */
const mockValidateKey = vi.fn()

vi.mock('@/services/migration-api', () => ({
  migrationApi: {
    validateKey: (...args: unknown[]) => mockValidateKey(...args),
  },
}))

beforeEach(() => {
  mockValidateKey.mockReset()
})

afterEach(() => {
  cleanup()
})

describe('Property 9: API Key 검증 후 조직 목록 표시', () => {
  it('displays all organization names after successful validation and allows proceeding', async () => {
    // Use alphanumeric strings to avoid rendering issues with special chars
    const orgNameArb = fc.stringMatching(/^[a-zA-Z][a-zA-Z0-9_-]{0,19}$/)
    const orgListArb = fc.array(orgNameArb, { minLength: 1, maxLength: 5 })
      .map(orgs => [...new Set(orgs)])
      .filter(orgs => orgs.length > 0)

    await fc.assert(
      fc.asyncProperty(orgListArb, async (organizations) => {
        cleanup()
        mockValidateKey.mockResolvedValue({
          data: { valid: true, organizations },
        })

        const onApiKeyChange = vi.fn()
        const onValidated = vi.fn()

        render(
          <ApiKeyStep apiKey="test-key" onApiKeyChange={onApiKeyChange} onValidated={onValidated} />
        )

        // Click validate button
        fireEvent.click(screen.getByRole('button', { name: '검증' }))

        // Wait for organizations to appear
        await waitFor(() => {
          for (const org of organizations) {
            expect(screen.getByTestId(`org-${org}`)).toBeDefined()
            expect(screen.getByTestId(`org-${org}`).textContent).toBe(org)
          }
        })

        // Click first org to proceed to Step 2
        fireEvent.click(screen.getByTestId(`org-${organizations[0]}`))
        expect(onValidated).toHaveBeenCalledTimes(1)

        cleanup()
      }),
      { numRuns: 5 },
    )
  })
})
