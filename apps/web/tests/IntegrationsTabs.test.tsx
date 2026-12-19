/**
 * 연동 · 런타임: 로그인 방식 요약, VCS 프로바이더 목록
 * 모의 응답은 서버 모양을 따른다:
 * - GET /v1/admin/auth/settings → AuthSettings (google_oauth · saml · local_auth_enabled · email_whitelist · session_timeout_minutes · refresh_token_expire_days)
 * - VCS 프로바이더 → VCSProvider
 */
import { describe, it, expect, vi } from 'vitest'
import { fireEvent, render, screen, within } from '@testing-library/react'

globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver

vi.mock('@/hooks/use-toast', () => ({ useToast: () => ({ toast: vi.fn() }) }))

const settings = {
  google_oauth: { enabled: true, client_id: 'cid', client_secret: '****abcd', allowed_domains: ['example.com'] },
  saml: null,
  local_auth_enabled: true,
  email_whitelist: ['@example.com'],
  session_timeout_minutes: 60,
  refresh_token_expire_days: 14,
}
vi.mock('@/hooks/useAuthSettings', () => ({
  useAuthSettings: () => ({
    settings, loading: false, error: null, refetch: vi.fn(),
    updateGoogle: vi.fn(), disableGoogle: vi.fn(), updateSAML: vi.fn(), disableSAML: vi.fn(), testSAML: vi.fn(),
    updateLocalAuth: vi.fn(), updateEmailWhitelist: vi.fn(), updateSessionTimeout: vi.fn(),
  }),
}))

vi.mock('@/hooks/useVCSProviders', () => ({
  useVCSProviders: () => ({
    providers: [
      { id: 'vp-1', name: 'owen-infra GitHub', provider_type: 'github_app', app_id: 1, app_name: 'osi-owen-infra', installation_id: 42, created_at: '2026-01-02T00:00:00Z', updated_at: null, created_by: 'owen' },
      { id: 'vp-2', name: 'personal', provider_type: 'github_app', app_id: 2, app_name: 'osi-personal', installation_id: null, created_at: '2026-01-03T00:00:00Z', updated_at: null, created_by: 'owen' },
    ],
    loading: false,
    error: null,
  }),
}))
vi.mock('../src/components/settings/VCSProviderForm', () => ({
  VCSProviderForm: ({ providerId }: { providerId?: string }) => <div>편집: {providerId ?? '새 프로바이더'}</div>,
}))

import { AuthSettingsTab } from '../src/components/settings/AuthSettingsTab'
import { VCSProviderTab } from '../src/components/settings/VCSProviderTab'

describe('AuthSettingsTab', () => {
  it('summarises which login methods are on', () => {
    render(<AuthSettingsTab />)
    const methods = within(screen.getByRole('region', { name: '로그인 방식' })).getAllByRole('listitem')
    expect(methods.map((m) => m.textContent?.includes('사용 중'))).toEqual([true, true, false])
    expect(methods[2].textContent).toContain('SAML 2.0')
  })
})

describe('VCSProviderTab', () => {
  it('lists providers with install state and opens one for editing', () => {
    render(<VCSProviderTab />)
    const section = screen.getByRole('region', { name: /VCS 프로바이더 2/ })
    const rows = within(section).getAllByRole('listitem')
    expect(rows[0].textContent).toContain('설치됨')
    expect(rows[1].textContent).toContain('미설치')
    expect(rows[0].textContent).toContain('osi-owen-infra')
    fireEvent.click(within(rows[1]).getByRole('button'))
    expect(screen.getByText('편집: vp-2')).toBeDefined()
  })
})
