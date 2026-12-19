/**
 * Property 8: UI auth_mode 조건부 필드 표시 및 검증
 *
 * **Validates: Requirements 5.2, 5.3, 5.4, 5.5**
 *
 * For any auth_mode selection:
 * - "assume_role" → oidc_role_arn, oidc_issuer_url, assume_role_arn fields visible
 * - Client-side validation fires when required fields are empty in assume_role mode
 * - PUT payload includes assume_role_arn when saving in assume_role mode
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import * as fc from 'fast-check'

/* ── mocks ─────────────────────────────────────────────── */

let hookReturn: Record<string, unknown>
const mockToast = vi.fn()

const defaultSettings = {
  s3_bucket: 'test-bucket',
  s3_region: 'us-east-1',
  s3_endpoint_url: null,
  kms_key_id: null,
  dynamodb_table: 'test-locks',
  dynamodb_region: 'us-east-1',
  auth_mode: 'local' as const,
  aws_profile: 'default',
  oidc_role_arn: null,
  oidc_issuer_url: null,
  assume_role_arn: null,
  updated_at: null,
  updated_by: null,
}

function makeHook(overrides: Partial<typeof hookReturn> = {}) {
  return {
    settings: defaultSettings,
    loading: false,
    error: null,
    saving: false,
    testingS3: false,
    testingDynamoDB: false,
    testingAWSAuth: false,
    awsIdentity: null,
    refetch: vi.fn(),
    save: vi.fn().mockResolvedValue(defaultSettings),
    testS3: vi.fn().mockResolvedValue({ success: true, message: 'OK' }),
    testDynamoDB: vi.fn().mockResolvedValue({ success: true, message: 'OK' }),
    testAWSAuth: vi.fn().mockResolvedValue({ success: true, message: 'OK', account_id: '123456789012', arn: 'arn:aws:iam::123456789012:user/admin' }),
    ...overrides,
  }
}

vi.mock('@/hooks/useBackendSettings', () => ({
  useBackendSettings: () => hookReturn,
}))

vi.mock('@/hooks/use-toast', () => ({
  useToast: () => ({ toast: mockToast }),
}))

import { BackendSettingsTab } from '../src/components/settings/BackendSettingsTab'

beforeEach(() => {
  hookReturn = makeHook()
  mockToast.mockClear()
})

/* ── property tests ────────────────────────────────────── */

describe('Property 8: UI auth_mode 조건부 필드 표시 및 검증', () => {
  it('auth_mode changes show/hide correct fields for any mode sequence', () => {
    const authModeArb = fc.constantFrom('local' as const, 'oidc' as const, 'assume_role' as const)
    const sequenceArb = fc.array(authModeArb, { minLength: 1, maxLength: 5 })

    fc.assert(
      fc.property(sequenceArb, (modes) => {
        const { unmount } = render(<BackendSettingsTab />)

        for (const mode of modes) {
          const labelMap: Record<string, string> = {
            local: '로컬 프로파일',
            oidc: 'OIDC Provider',
            assume_role: 'OIDC + Assume Role',
          }
          fireEvent.click(screen.getByLabelText(labelMap[mode]))

          if (mode === 'local') {
            expect(screen.getByLabelText('AWS Profile')).toBeDefined()
            expect(screen.queryByLabelText(/OIDC Role ARN/)).toBeNull()
            expect(screen.queryByLabelText(/OIDC Issuer URL/)).toBeNull()
            expect(screen.queryByLabelText(/Assume Role ARN/)).toBeNull()
          } else if (mode === 'oidc') {
            expect(screen.queryByLabelText('AWS Profile')).toBeNull()
            expect(screen.getByLabelText(/OIDC Role ARN/)).toBeDefined()
            expect(screen.getByLabelText(/OIDC Issuer URL/)).toBeDefined()
            expect(screen.queryByLabelText(/Assume Role ARN/)).toBeNull()
          } else {
            // assume_role
            expect(screen.queryByLabelText('AWS Profile')).toBeNull()
            expect(screen.getByLabelText(/OIDC Role ARN/)).toBeDefined()
            expect(screen.getByLabelText(/OIDC Issuer URL/)).toBeDefined()
            expect(screen.getByLabelText(/Assume Role ARN/)).toBeDefined()
          }
        }

        unmount()
      }),
      { numRuns: 5 },
    )
  })

  it('assume_role mode with empty fields shows validation error on save', () => {
    // Generate random subsets of empty fields to verify all validation paths
    const emptyFieldArb = fc.record({
      oidcRoleArn: fc.constantFrom('', '  '),
      oidcIssuerUrl: fc.constant('https://oidc.example.com'),
      assumeRoleArn: fc.constant('arn:aws:iam::123456789012:role/TestRole'),
    })

    fc.assert(
      fc.property(emptyFieldArb, (fields) => {
        hookReturn = makeHook()
        const { unmount } = render(<BackendSettingsTab />)

        // Switch to assume_role
        fireEvent.click(screen.getByLabelText('OIDC + Assume Role'))

        // Fill in fields
        fireEvent.change(screen.getByLabelText(/OIDC Role ARN/), { target: { value: fields.oidcRoleArn } })
        fireEvent.change(screen.getByLabelText(/OIDC Issuer URL/), { target: { value: fields.oidcIssuerUrl } })
        fireEvent.change(screen.getByLabelText(/Assume Role ARN/), { target: { value: fields.assumeRoleArn } })

        // Click save
        fireEvent.click(screen.getByRole('button', { name: '저장' }))

        // Since oidcRoleArn is empty, validation error should appear
        expect(screen.getByText(/필수입니다/)).toBeDefined()
        // save should NOT have been called
        expect(hookReturn.save).not.toHaveBeenCalled()

        unmount()
      }),
      { numRuns: 5 },
    )
  })

  it('assume_role mode with all fields filled includes assume_role_arn in save payload', async () => {
    hookReturn = makeHook()
    const { unmount } = render(<BackendSettingsTab />)

    // Switch to assume_role
    fireEvent.click(screen.getByLabelText('OIDC + Assume Role'))

    // Fill all required fields
    fireEvent.change(screen.getByLabelText(/OIDC Role ARN/), { target: { value: 'arn:aws:iam::111111111111:role/Root' } })
    fireEvent.change(screen.getByLabelText(/OIDC Issuer URL/), { target: { value: 'https://oidc.example.com' } })
    fireEvent.change(screen.getByLabelText(/Assume Role ARN/), { target: { value: 'arn:aws:iam::222222222222:role/Ops' } })

    // Click save
    fireEvent.click(screen.getByRole('button', { name: '저장' }))

    await waitFor(() => {
      expect(hookReturn.save).toHaveBeenCalledTimes(1)
    })

    const payload = hookReturn.save.mock.calls[0][0]
    expect(payload.auth_mode).toBe('assume_role')
    expect(payload.assume_role_arn).toBe('arn:aws:iam::222222222222:role/Ops')
    expect(payload.oidc_role_arn).toBe('arn:aws:iam::111111111111:role/Root')
    expect(payload.oidc_issuer_url).toBe('https://oidc.example.com')

    unmount()
  })

  it('assume_role mode with empty fields shows validation error on connection test', () => {
    // Test that connection test also validates
    const emptyFieldArb = fc.constantFrom('oidc_role_arn', 'oidc_issuer_url', 'assume_role_arn')

    fc.assert(
      fc.property(emptyFieldArb, (emptyField) => {
        hookReturn = makeHook()
        const { unmount } = render(<BackendSettingsTab />)

        // Switch to assume_role
        fireEvent.click(screen.getByLabelText('OIDC + Assume Role'))

        // Fill all fields except the one we want empty
        const values: Record<string, string> = {
          oidc_role_arn: 'arn:aws:iam::111111111111:role/Root',
          oidc_issuer_url: 'https://oidc.example.com',
          assume_role_arn: 'arn:aws:iam::222222222222:role/Ops',
        }
        values[emptyField] = ''

        fireEvent.change(screen.getByLabelText(/OIDC Role ARN/), { target: { value: values.oidc_role_arn } })
        fireEvent.change(screen.getByLabelText(/OIDC Issuer URL/), { target: { value: values.oidc_issuer_url } })
        fireEvent.change(screen.getByLabelText(/Assume Role ARN/), { target: { value: values.assume_role_arn } })

        // Click connection test (first 연결 테스트 button)
        const testButtons = screen.getAllByRole('button', { name: /연결 테스트/ })
        fireEvent.click(testButtons[0])

        // Validation error should appear
        expect(screen.getByText(/필수입니다/)).toBeDefined()
        // testAWSAuth should NOT have been called
        expect(hookReturn.testAWSAuth).not.toHaveBeenCalled()

        unmount()
      }),
      { numRuns: 5 },
    )
  })
})
