/**
 * Property 16: auth_mode에 따른 UI 조건부 필드 표시
 *
 * **Validates: Requirements 12.3, 12.4**
 *
 * For any auth_mode selection:
 * - "local" → aws_profile field visible, oidc fields hidden
 * - "oidc" → oidc_role_arn and oidc_issuer_url visible, aws_profile hidden
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import * as fc from 'fast-check'
import { BackendSettingsTab } from '../src/components/settings/BackendSettingsTab'

const mockSettings = {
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
  updated_at: null,
  updated_by: null,
}

vi.mock('@/hooks/useBackendSettings', () => ({
  useBackendSettings: () => ({
    settings: mockSettings,
    loading: false,
    error: null,
    saving: false,
    testingS3: false,
    testingDynamoDB: false,
    testingAWSAuth: false,
    awsIdentity: null,
    refetch: vi.fn(),
    save: vi.fn(),
    testS3: vi.fn(),
    testDynamoDB: vi.fn(),
    testAWSAuth: vi.fn(),
  }),
}))

vi.mock('@/hooks/use-toast', () => ({
  useToast: () => ({ toast: vi.fn() }),
}))

describe('Property 16: auth_mode에 따른 UI 조건부 필드 표시', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('auth_mode toggles conditional fields correctly for any sequence of mode switches', () => {
    const authModeArb = fc.constantFrom('local' as const, 'oidc' as const)
    const sequenceArb = fc.array(authModeArb, { minLength: 1, maxLength: 10 })

    fc.assert(
      fc.property(sequenceArb, (modes) => {
        const { unmount } = render(<BackendSettingsTab />)

        for (const mode of modes) {
          // Click the appropriate radio button
          const radioLabel = mode === 'local' ? '로컬 프로파일' : 'OIDC Provider'
          fireEvent.click(screen.getByLabelText(radioLabel))

          if (mode === 'local') {
            // aws_profile should be visible
            expect(screen.getByLabelText('AWS Profile')).toBeDefined()
            // oidc fields should be hidden
            expect(screen.queryByLabelText(/OIDC Role ARN/)).toBeNull()
            expect(screen.queryByLabelText(/OIDC Issuer URL/)).toBeNull()
          } else {
            // oidc fields should be visible
            expect(screen.getByLabelText(/OIDC Role ARN/)).toBeDefined()
            expect(screen.getByLabelText(/OIDC Issuer URL/)).toBeDefined()
            // aws_profile should be hidden
            expect(screen.queryByLabelText('AWS Profile')).toBeNull()
          }
        }

        unmount()
      }),
      { numRuns: 10 },
    )
  })
})
