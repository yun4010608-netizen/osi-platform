/**
 * Unit tests for BackendSettingsTab UI
 * Requirements: 7.1-7.8, 7.10, 12.1-12.8
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'

/* ── mocks ─────────────────────────────────────────────── */

let hookReturn: Record<string, unknown>
const mockToast = vi.fn()

const defaultSettings = {
  s3_bucket: 'my-bucket',
  s3_region: 'ap-northeast-2',
  s3_endpoint_url: null,
  kms_key_id: null,
  dynamodb_table: 'my-locks',
  dynamodb_region: 'ap-northeast-2',
  auth_mode: 'local' as const,
  aws_profile: 'default',
  oidc_role_arn: null,
  oidc_issuer_url: null,
  updated_at: null,
  updated_by: null,
}

vi.mock('@/hooks/useBackendSettings', () => ({
  useBackendSettings: () => hookReturn,
}))

vi.mock('@/hooks/use-toast', () => ({
  useToast: () => ({ toast: mockToast }),
}))

vi.mock('@/contexts/OsiAuthContext', () => ({
  useOsiAuth: () => ({ hasPermission: () => true }),
}))

vi.mock('@/hooks/useAuth', () => ({
  useAuth: () => ({ user: { username: 'u', teams: [] } }),
}))

import { BackendSettingsTab } from '../src/components/settings/BackendSettingsTab'

/* We also need SettingsPage for the tab-list test */
import SettingsPage from '../src/pages/SettingsPage'

/* Mock other tabs to keep SettingsPage lightweight */
vi.mock('@/components/settings/AuthSettingsTab', () => ({
  AuthSettingsTab: () => <div>AuthSettingsTab</div>,
}))
vi.mock('@/components/settings/UsersTab', () => ({
  UsersTab: () => <div>UsersTab</div>,
}))
vi.mock('@/components/settings/TeamsTab', () => ({
  TeamsTab: () => <div>TeamsTab</div>,
}))
vi.mock('@/components/settings/VCSProviderTab', () => ({
  VCSProviderTab: () => <div>VCSProviderTab</div>,
}))
vi.mock('@/components/settings/OrgGeneralSection', () => ({
  OrgGeneralSection: () => <div>OrgGeneralSection</div>,
}))
vi.mock('@/components/org/OrgMembersTab', () => ({
  OrgMembersTab: () => <div>OrgMembersTab</div>,
}))

/* ── helpers ────────────────────────────────────────────── */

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

beforeEach(() => {
  hookReturn = makeHook()
  mockToast.mockClear()
})

/* ── tests ──────────────────────────────────────────────── */

describe('SettingsPage tab list', () => {
  it('"State · 잠금" (백엔드 설정) tab exists in the 연동 · 런타임 tab list (Req 7.1)', () => {
    render(<MemoryRouter initialEntries={['/settings?tab=vcs']}><SettingsPage /></MemoryRouter>)
    const tabs = screen.getByRole('navigation', { name: '연동 · 런타임 탭' })
    expect(within(tabs).getByRole('link', { name: 'State · 잠금' }).getAttribute('href')).toBe('/settings?tab=backend')
  })
})

describe('BackendSettingsTab sections', () => {
  it('"AWS 인증" section is above "State 저장소 (S3)" and "DynamoDB Lock Table" (Req 12.1)', () => {
    render(<BackendSettingsTab />)
    const headings = screen.getAllByRole('heading', { level: 3 })
    const titles = headings.map((h) => h.textContent)
    const awsIdx = titles.indexOf('AWS 인증')
    const s3Idx = titles.indexOf('State 저장소 (S3)')
    const dynamoIdx = titles.indexOf('DynamoDB Lock Table')
    expect(awsIdx).toBeGreaterThanOrEqual(0)
    expect(s3Idx).toBeGreaterThan(awsIdx)
    expect(dynamoIdx).toBeGreaterThan(s3Idx)
  })
})

describe('auth_mode radio buttons', () => {
  it('renders "로컬 프로파일" and "OIDC Provider" radio buttons (Req 12.2)', () => {
    render(<BackendSettingsTab />)
    expect(screen.getByLabelText('로컬 프로파일')).toBeDefined()
    expect(screen.getByLabelText('OIDC Provider')).toBeDefined()
  })

  it('auth_mode change toggles conditional fields (Req 12.3, 12.4)', () => {
    render(<BackendSettingsTab />)
    // Default is local → aws_profile visible
    expect(screen.getByLabelText('AWS Profile')).toBeDefined()
    expect(screen.queryByLabelText(/OIDC Role ARN/)).toBeNull()

    // Switch to oidc
    fireEvent.click(screen.getByLabelText('OIDC Provider'))
    expect(screen.queryByLabelText('AWS Profile')).toBeNull()
    expect(screen.getByLabelText(/OIDC Role ARN/)).toBeDefined()
    expect(screen.getByLabelText(/OIDC Issuer URL/)).toBeDefined()
  })
})

describe('AWS auth test success', () => {
  it('shows Account ID and ARN on success (Req 12.5)', async () => {
    hookReturn = makeHook({
      awsIdentity: { account_id: '123456789012', arn: 'arn:aws:iam::123456789012:user/admin' },
    })
    render(<BackendSettingsTab />)
    expect(screen.getByText(/Account ID: 123456789012/)).toBeDefined()
    expect(screen.getByText(/arn:aws:iam::123456789012:user\/admin/)).toBeDefined()
  })
})

describe('client-side validation', () => {
  it('auth_mode "oidc" with empty oidc_role_arn shows validation error (Req 12.7)', async () => {
    render(<BackendSettingsTab />)
    // Switch to oidc
    fireEvent.click(screen.getByLabelText('OIDC Provider'))
    // Leave oidc_role_arn empty, click save
    fireEvent.click(screen.getByRole('button', { name: '저장' }))

    await waitFor(() => {
      expect(screen.getByText(/OIDC 모드에서는 Role ARN이 필수입니다/)).toBeDefined()
    })
    // save should NOT have been called
    expect(hookReturn.save).not.toHaveBeenCalled()
  })
})

describe('save button', () => {
  it('sends PUT with AWS Auth fields on click (Req 7.5, 12.6)', async () => {
    render(<BackendSettingsTab />)
    fireEvent.click(screen.getByRole('button', { name: '저장' }))

    await waitFor(() => {
      expect(hookReturn.save).toHaveBeenCalledTimes(1)
    })

    const payload = hookReturn.save.mock.calls[0][0]
    expect(payload).toHaveProperty('auth_mode', 'local')
    expect(payload).toHaveProperty('aws_profile')
    expect(payload).toHaveProperty('s3_bucket')
    expect(payload).toHaveProperty('dynamodb_table')
  })

  it('save failure shows error notification (Req 7.8)', async () => {
    hookReturn = makeHook({
      save: vi.fn().mockRejectedValue(new Error('fail')),
    })
    render(<BackendSettingsTab />)
    fireEvent.click(screen.getByRole('button', { name: '저장' }))

    await waitFor(() => {
      expect(mockToast).toHaveBeenCalledWith(
        expect.objectContaining({ variant: 'destructive', title: '저장 실패' }),
      )
    })
  })
})

describe('connection test buttons', () => {
  it('S3 test button sends POST (Req 7.6)', async () => {
    render(<BackendSettingsTab />)
    const testButtons = screen.getAllByRole('button', { name: /연결 테스트/ })
    // S3 test button is the second one (after AWS auth)
    fireEvent.click(testButtons[1])

    await waitFor(() => {
      expect(hookReturn.testS3).toHaveBeenCalledTimes(1)
    })
  })

  it('DynamoDB test button sends POST (Req 7.7)', async () => {
    render(<BackendSettingsTab />)
    const testButtons = screen.getAllByRole('button', { name: /연결 테스트/ })
    // DynamoDB test button is the third one
    fireEvent.click(testButtons[2])

    await waitFor(() => {
      expect(hookReturn.testDynamoDB).toHaveBeenCalledTimes(1)
    })
  })

  it('AWS Auth test button sends POST (Req 12.5)', async () => {
    render(<BackendSettingsTab />)
    const testButtons = screen.getAllByRole('button', { name: /연결 테스트/ })
    // AWS auth test button is the first one
    fireEvent.click(testButtons[0])

    await waitFor(() => {
      expect(hookReturn.testAWSAuth).toHaveBeenCalledTimes(1)
    })
  })
})

describe('loading/saving states', () => {
  it('saving disables buttons and shows loading (Req 7.10, 12.8)', () => {
    hookReturn = makeHook({ saving: true })
    render(<BackendSettingsTab />)

    const saveBtn = screen.getByRole('button', { name: /저장/ })
    expect(saveBtn).toHaveProperty('disabled', true)

    const testButtons = screen.getAllByRole('button', { name: /연결 테스트/ })
    testButtons.forEach((btn) => {
      expect(btn).toHaveProperty('disabled', true)
    })
  })

  it('testingAWSAuth disables buttons (Req 12.8)', () => {
    hookReturn = makeHook({ testingAWSAuth: true })
    render(<BackendSettingsTab />)

    const saveBtn = screen.getByRole('button', { name: /저장/ })
    expect(saveBtn).toHaveProperty('disabled', true)
  })

  it('testingS3 disables buttons (Req 7.10)', () => {
    hookReturn = makeHook({ testingS3: true })
    render(<BackendSettingsTab />)

    const saveBtn = screen.getByRole('button', { name: /저장/ })
    expect(saveBtn).toHaveProperty('disabled', true)
  })

  it('testingDynamoDB disables buttons (Req 7.10)', () => {
    hookReturn = makeHook({ testingDynamoDB: true })
    render(<BackendSettingsTab />)

    const saveBtn = screen.getByRole('button', { name: /저장/ })
    expect(saveBtn).toHaveProperty('disabled', true)
  })
})
