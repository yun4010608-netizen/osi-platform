/**
 * Property 14: 수정 시 민감 필드 조건부 전송
 *
 * **Validates: Requirements 9.7**
 *
 * For any VCS Provider edit form state, when the admin enters new values
 * for sensitive fields (private_key_pem, webhook_secret, client_secret),
 * only those changed fields are included in the PUT payload.
 * Unchanged sensitive fields must NOT appear in the payload.
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, fireEvent, cleanup, waitFor } from '@testing-library/react'
import * as fc from 'fast-check'
import type { VCSProviderUpdateRequest } from '../src/types'

/* ── mocks ─────────────────────────────────────────────── */

let hookReturn: Record<string, unknown>
const stableToast = vi.fn()

vi.mock('@/hooks/useVCSProviders', () => ({
  useVCSProviders: () => hookReturn,
}))

vi.mock('@/hooks/use-toast', () => ({
  useToast: () => ({ toast: stableToast }),
}))

import { VCSProviderForm } from '../src/components/settings/VCSProviderForm'

/* ── helpers ────────────────────────────────────────────── */

const SENSITIVE_FIELDS = ['private_key_pem', 'webhook_secret', 'client_secret'] as const

const mockProvider = {
  id: 'test-provider-id',
  name: 'test-provider',
  provider_type: 'github_app',
  app_id: 12345,
  app_name: 'test-app',
  installation_id: null,
  created_at: '2024-01-01T00:00:00Z',
  updated_at: null,
  created_by: 'admin',
}

function makeHook(overrides: Partial<typeof hookReturn> = {}) {
  return {
    providers: [],
    loading: false,
    error: null,
    saving: false,
    deleting: false,
    testing: false,
    refetch: vi.fn(),
    getProvider: vi.fn().mockResolvedValue(mockProvider),
    createProvider: vi.fn(),
    updateProvider: vi.fn().mockResolvedValue({}),
    deleteProvider: vi.fn(),
    testConnection: vi.fn(),
    ...overrides,
  }
}

/* ── arbitraries ───────────────────────────────────────── */

/** Arbitrary: for each sensitive field, whether it is changed and its value */
const sensitiveFieldsArb = fc.record({
  private_key_pem: fc.record({
    changed: fc.boolean(),
    value: fc.stringMatching(/^[A-Za-z0-9]{5,30}$/),
  }),
  webhook_secret: fc.record({
    changed: fc.boolean(),
    value: fc.stringMatching(/^[A-Za-z0-9]{5,30}$/),
  }),
  client_secret: fc.record({
    changed: fc.boolean(),
    value: fc.stringMatching(/^[A-Za-z0-9]{5,30}$/),
  }),
})

/* ── tests ──────────────────────────────────────────────── */

describe('Property 14: 수정 시 민감 필드 조건부 전송', () => {
  beforeEach(() => {
    hookReturn = makeHook()
  })

  afterEach(() => {
    cleanup()
  })

  it('PUT payload includes only changed sensitive fields', { timeout: 30000 }, async () => {
    await fc.assert(
      fc.asyncProperty(sensitiveFieldsArb, async (fields) => {
        // Clean up previous render FIRST
        cleanup()

        // Create a completely fresh hook for each iteration
        hookReturn = makeHook()

        const onBack = vi.fn()

        // Render the form
        const { container } = render(
          <VCSProviderForm providerId="test-provider-id" onBack={onBack} />,
        )

        // Wait for the form to load (getProvider promise resolves, loadingProvider becomes false)
        await waitFor(() => {
          const nameInput = container.querySelector('#vcs-name') as HTMLInputElement
          expect(nameInput).not.toBeNull()
          expect(nameInput.value).toBe('test-provider')
        })

        // Type into sensitive fields that are marked as changed
        if (fields.private_key_pem.changed) {
          const el = container.querySelector('#vcs-private-key') as HTMLTextAreaElement
          fireEvent.change(el, { target: { value: fields.private_key_pem.value } })
        }
        if (fields.webhook_secret.changed) {
          const el = container.querySelector('#vcs-webhook-secret') as HTMLInputElement
          fireEvent.change(el, { target: { value: fields.webhook_secret.value } })
        }
        if (fields.client_secret.changed) {
          const el = container.querySelector('#vcs-client-secret') as HTMLInputElement
          fireEvent.change(el, { target: { value: fields.client_secret.value } })
        }

        // Submit the form
        const submitBtn = container.querySelector('button[type="submit"]') as HTMLButtonElement
        fireEvent.click(submitBtn)

        // Wait for the updateProvider to be called
        await waitFor(() => {
          expect(hookReturn.updateProvider).toHaveBeenCalledTimes(1)
        })

        const [providerId, payload] =
          hookReturn.updateProvider.mock.calls[0] as [string, VCSProviderUpdateRequest]

        expect(providerId).toBe('test-provider-id')

        // Verify: changed sensitive fields ARE in payload
        // Verify: unchanged sensitive fields are NOT in payload
        for (const field of SENSITIVE_FIELDS) {
          if (fields[field].changed) {
            expect(payload).toHaveProperty(field, fields[field].value)
          } else {
            expect(payload).not.toHaveProperty(field)
          }
        }
      }),
      { numRuns: 10 },
    )
  })
})
