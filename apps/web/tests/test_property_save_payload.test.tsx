/**
 * Property 17: 저장 시 AWS Auth 필드 포함
 *
 * **Validates: Requirements 12.6**
 *
 * For any random form state (per auth_mode), the PUT payload includes
 * S3, DynamoDB, and AWS Auth fields.
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import * as fc from 'fast-check'
import { BackendSettingsTab } from '../src/components/settings/BackendSettingsTab'
import type { GlobalBackendSettingsUpdate } from '../src/types'

let mockSave: ReturnType<typeof vi.fn>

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
    save: (...args: unknown[]) => mockSave(...args),
    testS3: vi.fn(),
    testDynamoDB: vi.fn(),
    testAWSAuth: vi.fn(),
  }),
}))

vi.mock('@/hooks/use-toast', () => ({
  useToast: () => ({ toast: vi.fn() }),
}))

/** Arbitrary for non-empty alphanumeric strings */
const nonEmptyStr = fc.string({ minLength: 1, maxLength: 20 }).filter((s) => s.trim().length > 0)

/** Arbitrary for form data per auth_mode */
const formDataArb = fc.oneof(
  // local mode
  fc.record({
    authMode: fc.constant('local' as const),
    awsProfile: nonEmptyStr,
    s3Bucket: nonEmptyStr,
    s3Region: nonEmptyStr,
    dynamodbTable: nonEmptyStr,
    dynamodbRegion: nonEmptyStr,
  }),
  // oidc mode
  fc.record({
    authMode: fc.constant('oidc' as const),
    oidcRoleArn: nonEmptyStr,
    oidcIssuerUrl: nonEmptyStr,
    s3Bucket: nonEmptyStr,
    s3Region: nonEmptyStr,
    dynamodbTable: nonEmptyStr,
    dynamodbRegion: nonEmptyStr,
  }),
)

describe('Property 17: 저장 시 AWS Auth 필드 포함', () => {
  beforeEach(() => {
    mockSave = vi.fn().mockResolvedValue(mockSettings)
  })

  it('PUT payload always includes S3, DynamoDB, and AWS Auth fields', { timeout: 30000 }, async () => {
    await fc.assert(
      fc.asyncProperty(formDataArb, async (formData) => {
        mockSave.mockClear()
        const { unmount } = render(<BackendSettingsTab />)

        // Select auth mode
        const radioLabel = formData.authMode === 'local' ? '로컬 프로파일' : 'OIDC Provider'
        fireEvent.click(screen.getByLabelText(radioLabel))

        // Fill S3 fields
        fireEvent.change(screen.getByLabelText(/S3 Bucket/), { target: { value: formData.s3Bucket } })
        fireEvent.change(screen.getByLabelText(/S3 Region/), { target: { value: formData.s3Region } })

        // Fill DynamoDB fields
        fireEvent.change(screen.getByLabelText(/DynamoDB Table/), { target: { value: formData.dynamodbTable } })
        fireEvent.change(screen.getByLabelText(/DynamoDB Region/), { target: { value: formData.dynamodbRegion } })

        // Fill auth-specific fields
        if (formData.authMode === 'local') {
          fireEvent.change(screen.getByLabelText('AWS Profile'), { target: { value: (formData as unknown).awsProfile } })
        } else {
          fireEvent.change(screen.getByLabelText(/OIDC Role ARN/), { target: { value: (formData as unknown).oidcRoleArn } })
          fireEvent.change(screen.getByLabelText(/OIDC Issuer URL/), { target: { value: (formData as unknown).oidcIssuerUrl } })
        }

        // Click save
        fireEvent.click(screen.getByRole('button', { name: '저장' }))

        await waitFor(() => {
          expect(mockSave).toHaveBeenCalledTimes(1)
        })

        const payload: GlobalBackendSettingsUpdate = mockSave.mock.calls[0][0]

        // S3 fields present
        expect(payload).toHaveProperty('s3_bucket')
        expect(payload).toHaveProperty('s3_region')

        // DynamoDB fields present
        expect(payload).toHaveProperty('dynamodb_table')
        expect(payload).toHaveProperty('dynamodb_region')

        // AWS Auth fields present
        expect(payload).toHaveProperty('auth_mode')
        expect(payload.auth_mode).toBe(formData.authMode)

        if (formData.authMode === 'local') {
          expect(payload).toHaveProperty('aws_profile')
          expect(typeof payload.aws_profile).toBe('string')
        } else {
          expect(payload).toHaveProperty('oidc_role_arn')
          expect(payload).toHaveProperty('oidc_issuer_url')
        }

        unmount()
      }),
      { numRuns: 5 },
    )
  })
})
