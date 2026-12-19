/**
 * 사용자 관리: 역할 안내 · 사용자 표 · 검색 · 줄마다 동작
 */
import { describe, it, expect, vi } from 'vitest'
import { fireEvent, render, screen, within } from '@testing-library/react'
import type { UserListItem } from '../src/types'

vi.mock('@/lib/format', () => ({ formatRelativeTime: (d: string) => `relative(${d})` }))

const users: UserListItem[] = [
  { username: 'owen', name: 'Owen', email: 'owen@example.com', role: 'administrator', is_active: true, created_at: '', last_login_at: '2024-01-10T00:00:00Z', otp_enabled: true, otp_verified: true },
  { username: 'mkim', name: '김민지', email: 'mkim@example.com', role: 'operator', is_active: false, created_at: '', otp_enabled: false, otp_verified: false },
]
vi.mock('@/hooks/useUsers', () => ({
  useUsers: () => ({ users, loading: false, error: null, refetch: vi.fn() }),
}))

vi.mock('../src/components/settings/InviteUserDialog', () => ({ InviteUserDialog: ({ open }: { open: boolean }) => (open ? <div>초대 대화 상자</div> : null) }))
vi.mock('../src/components/settings/EditUserDialog', () => ({ EditUserDialog: ({ user }: { user: UserListItem | null }) => (user ? <div>수정: {user.username}</div> : null) }))
vi.mock('../src/components/settings/DeleteUserDialog', () => ({ DeleteUserDialog: () => null }))
vi.mock('../src/components/settings/OTPManageDialog', () => ({ OTPManageDialog: () => null }))

import { UsersTab } from '../src/components/settings/UsersTab'

describe('UsersTab', () => {
  it('explains the three global roles', () => {
    render(<UsersTab />)
    expect(screen.getByText('조직 설정, 인증, 연동, 모든 프로젝트 관리')).toBeDefined()
    expect(screen.getByText('보기만 가능 · 감사 담당자용')).toBeDefined()
  })

  it('lists users with role, status, 2FA and last login', () => {
    render(<UsersTab />)
    const section = screen.getByRole('region', { name: /사용자/ })
    const rows = within(section).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(2)
    expect(rows[0].textContent).toContain('Owen')
    expect(rows[0].textContent).toContain('owen · owen@example.com')
    expect(rows[0].textContent).toContain('administrator')
    expect(rows[0].textContent).toContain('relative(2024-01-10T00:00:00Z)')
    expect(rows[1].textContent).toContain('비활성')
    expect(rows[1].textContent).toContain('—')
  })

  it('filters by name or email', () => {
    render(<UsersTab />)
    fireEvent.change(screen.getByRole('searchbox', { name: '이름, 이메일로 찾기' }), { target: { value: 'mkim@' } })
    const rows = within(screen.getByRole('region', { name: /사용자/ })).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(1)
    expect(rows[0].textContent).toContain('김민지')
  })

  it('opens invite and edit for a row', () => {
    render(<UsersTab />)
    fireEvent.click(screen.getByRole('button', { name: /사용자 초대/ }))
    expect(screen.getByText('초대 대화 상자')).toBeDefined()
    fireEvent.click(screen.getByRole('button', { name: '김민지 수정' }))
    expect(screen.getByText('수정: mkim')).toBeDefined()
  })
})
