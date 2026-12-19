/**
 * 내 계정: 프로필 · 비밀번호 변경 · CLI 연결 안내 · API 토큰
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'

vi.mock('@/hooks/useAuth', () => ({
  useAuth: () => ({
    user: {
      username: 'owen', name: 'Owen', email: 'owen@example.com', role: 'administrator', must_change_password: false,
      teams: [{ id: 't-1', name: 'platform-admins', team_role: 'admin' }],
    },
  }),
}))
vi.mock('@/hooks/useOrganization', () => ({ useOrganization: () => ({ org: { id: 'o-1', name: 'owen-infra' } }) }))
const mockToast = vi.fn()
vi.mock('@/hooks/use-toast', () => ({ useToast: () => ({ toast: mockToast }) }))
const changePassword = vi.fn()
vi.mock('@/services/auth-api', () => ({ authApi: { changePassword: (...a: unknown[]) => changePassword(...a) } }))
vi.mock('@/components/settings/ApiTokensTab', () => ({ ApiTokensTab: () => <div data-testid="api-tokens" /> }))

import AccountSettingsPage from '../src/pages/AccountSettingsPage'

beforeEach(() => {
  vi.clearAllMocks()
  changePassword.mockResolvedValue({})
})

describe('AccountSettingsPage', () => {
  it('shows the profile with role and team admin roles', () => {
    render(<AccountSettingsPage />)
    expect(screen.getByRole('heading', { level: 1, name: 'Owen' })).toBeDefined()
    const profile = screen.getByRole('region', { name: '프로필' })
    expect(profile.textContent).toContain('owen@example.com')
    expect(profile.textContent).toContain('administrator')
    expect(profile.textContent).toContain('platform-admins 팀 관리자')
  })

  it('shows a cloud block for this host and organization', () => {
    render(<AccountSettingsPage />)
    const cli = screen.getByRole('region', { name: 'CLI로 연결' })
    expect(cli.textContent).toContain(`hostname     = "${window.location.host}"`)
    expect(cli.textContent).toContain('organization = "owen-infra"')
  })

  it('keeps the API token list', () => {
    render(<AccountSettingsPage />)
    expect(screen.getByTestId('api-tokens')).toBeDefined()
  })

  it('changes the password only when both new values match', async () => {
    render(<AccountSettingsPage />)
    fireEvent.click(screen.getByRole('button', { name: '변경' }))
    fireEvent.change(screen.getByLabelText('지금 비밀번호'), { target: { value: 'old-pass' } })
    fireEvent.change(screen.getByLabelText('새 비밀번호'), { target: { value: 'new-pass-1' } })
    fireEvent.change(screen.getByLabelText('새 비밀번호 확인'), { target: { value: 'new-pass-2' } })
    expect(screen.getByText('새 비밀번호가 서로 다릅니다.')).toBeDefined()
    const submit = within(screen.getByRole('dialog')).getByRole('button', { name: '변경' }) as HTMLButtonElement
    expect(submit.disabled).toBe(true)

    fireEvent.change(screen.getByLabelText('새 비밀번호 확인'), { target: { value: 'new-pass-1' } })
    fireEvent.click(submit)
    await waitFor(() => expect(changePassword).toHaveBeenCalledWith('old-pass', 'new-pass-1'))
    await waitFor(() => expect(mockToast).toHaveBeenCalledWith({ title: '비밀번호를 바꿨습니다.' }))
  })
})
