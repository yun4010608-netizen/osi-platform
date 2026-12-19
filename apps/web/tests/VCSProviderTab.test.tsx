/**
 * Unit tests for VCS 연동 탭 UI
 * Requirements: 8.1, 8.4, 8.5
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, within, fireEvent } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'

/* ── mocks ─────────────────────────────────────────────── */

let hookReturn: Record<string, unknown>

vi.mock('@/hooks/useVCSProviders', () => ({
  useVCSProviders: () => hookReturn,
}))

vi.mock('@/hooks/use-toast', () => ({
  useToast: () => ({ toast: vi.fn() }),
}))

vi.mock('@/contexts/OsiAuthContext', () => ({
  useOsiAuth: () => ({ hasPermission: () => true }),
}))

vi.mock('@/hooks/useAuth', () => ({
  useAuth: () => ({ user: { username: 'u', teams: [] } }),
}))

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
vi.mock('@/components/settings/BackendSettingsTab', () => ({
  BackendSettingsTab: () => <div>BackendSettingsTab</div>,
}))
vi.mock('@/components/settings/OrgGeneralSection', () => ({
  OrgGeneralSection: () => <div>OrgGeneralSection</div>,
}))
vi.mock('@/components/org/OrgMembersTab', () => ({
  OrgMembersTab: () => <div>OrgMembersTab</div>,
}))

import { VCSProviderTab } from '../src/components/settings/VCSProviderTab'
import SettingsPage from '../src/pages/SettingsPage'

/* ── helpers ────────────────────────────────────────────── */

function makeHook(overrides: Partial<typeof hookReturn> = {}) {
  return {
    providers: [],
    loading: false,
    error: null,
    saving: false,
    deleting: false,
    testing: false,
    refetch: vi.fn(),
    getProvider: vi.fn(),
    createProvider: vi.fn(),
    updateProvider: vi.fn(),
    deleteProvider: vi.fn(),
    testConnection: vi.fn(),
    ...overrides,
  }
}

beforeEach(() => {
  hookReturn = makeHook()
})

/* ── tests ──────────────────────────────────────────────── */

describe('SettingsPage tab list', () => {
  it('"VCS" (VCS 연동) tab exists in the 연동 · 런타임 tab list (Req 8.1)', () => {
    render(<MemoryRouter initialEntries={['/settings?tab=vcs']}><SettingsPage /></MemoryRouter>)
    const tabs = screen.getByRole('navigation', { name: '연동 · 런타임 탭' })
    expect(within(tabs).getByRole('link', { name: 'VCS' }).getAttribute('href')).toBe('/settings?tab=vcs')
  })
})

describe('VCSProviderTab empty state', () => {
  it('shows empty state message when no providers exist (Req 8.5)', () => {
    render(<VCSProviderTab />)
    expect(
      screen.getByText('등록된 VCS Provider가 없습니다.'),
    ).toBeDefined()
  })
})

describe('VCSProviderTab add button', () => {
  it('"수동 등록" button exists (Req 8.4)', () => {
    render(<VCSProviderTab />)
    expect(screen.getByRole('button', { name: /수동 등록/ })).toBeDefined()
  })

  it('"GitHub App 자동 생성" button exists', () => {
    render(<VCSProviderTab />)
    expect(screen.getByRole('button', { name: /GitHub App 자동 생성/ })).toBeDefined()
  })

  it('accepts an organization or a personal account and lists the app permissions', () => {
    render(<VCSProviderTab />)
    fireEvent.click(screen.getByRole('button', { name: /GitHub App 자동 생성/ }))
    const dialog = screen.getByRole('dialog')
    expect(within(dialog).getByLabelText('GitHub 조직 또는 개인 계정 이름')).toBeDefined()
    expect(dialog.textContent).toContain('contents · metadata 읽기, pull requests · commit statuses 쓰기')
  })
})
