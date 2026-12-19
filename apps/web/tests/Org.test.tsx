/**
 * 조직 일반 · 멤버
 * - 이름 바꾸기는 관리자만 (서버 require_admin), 진행 중(pending_name)이면 막고 안내
 * - 409 {message, workspaces} 는 막힌 워크스페이스를, 422 는 서버 문구를 보여 준다
 * - 멤버 초대 · 역할 · 제거도 관리자만
 * 모의 응답은 서버(workspace/routes/org.py) 응답 모양을 그대로 따른다.
 */
import { MemoryRouter } from 'react-router-dom'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import type { Organization, OrgMember } from '../src/types'

vi.mock('@/lib/format', () => ({ formatRelativeTime: (d: string) => `relative(${d})` }))
const mockToast = vi.fn()
vi.mock('@/hooks/use-toast', () => ({ useToast: () => ({ toast: mockToast }) }))

const auth = { role: 'administrator' as string }
vi.mock('@/contexts/OsiAuthContext', () => ({
  useOsiAuth: () => ({
    userRole: auth.role,
    hasPermission: (p: string) => auth.role === 'administrator' && (p === 'org:update' || p === 'org:manage_members'),
  }),
}))

const update = vi.fn()
const listMembers = vi.fn()
const inviteMember = vi.fn()
const updateMemberRole = vi.fn()
const removeMember = vi.fn()
vi.mock('@/services/org-api', () => ({
  orgApi: {
    update: (...a: unknown[]) => update(...a),
    listMembers: (...a: unknown[]) => listMembers(...a),
    inviteMember: (...a: unknown[]) => inviteMember(...a),
    updateMemberRole: (...a: unknown[]) => updateMemberRole(...a),
    removeMember: (...a: unknown[]) => removeMember(...a),
  },
}))

import { OrgSettingsTab } from '../src/components/org/OrgSettingsTab'
import { OrgMembersTab } from '../src/components/org/OrgMembersTab'

// GET /api/v1/org 응답 모양
const org: Organization = {
  id: 'org-1',
  name: 'owen-infra',
  pending_name: null,
  description: '',
  slug: 'owen-infra',
  plan: 'team',
  member_count: 3,
  project_count: 2,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

function axiosError(status: number, detail: unknown) {
  return Object.assign(new Error(`status ${status}`), { response: { status, data: { detail } } })
}

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'administrator'
})

describe('OrgSettingsTab', () => {
  function rename(to: string) {
    fireEvent.change(screen.getByLabelText('새 이름'), { target: { value: to } })
    fireEvent.click(screen.getByRole('button', { name: '이름 바꾸기' }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '바꾸기' }))
  }

  it('renames after confirming and reloads the organization', async () => {
    update.mockResolvedValue({ data: { message: 'ok', name: 'owen-lab' } })
    const onChanged = vi.fn()
    render(<OrgSettingsTab org={org} onChanged={onChanged} />)
    rename('owen-lab')
    await waitFor(() => expect(update).toHaveBeenCalledWith({ name: 'owen-lab' }))
    await waitFor(() => expect(onChanged).toHaveBeenCalled())
    expect(mockToast).toHaveBeenCalledWith({ title: "조직 이름을 'owen-lab' 으로 바꿨습니다." })
  })

  it('checks the name like the server before sending', () => {
    render(<OrgSettingsTab org={org} />)
    fireEvent.change(screen.getByLabelText('새 이름'), { target: { value: 'a/b' } })
    expect(screen.getByText("조직 이름에 '/' 나 제어 문자를 쓸 수 없습니다.")).toBeDefined()
    expect((screen.getByRole('button', { name: '이름 바꾸기' }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('lists the workspaces that block a rename (409)', async () => {
    update.mockRejectedValue(
      axiosError(409, {
        message: '실행 중이거나 승인을 기다리는 Run 이 있어 이름을 바꿀 수 없습니다: prod-eks',
        workspaces: ['prod-eks', 'stg-rds'],
      }),
    )
    render(<OrgSettingsTab org={org} />)
    rename('owen-lab')
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain('실행 중이거나 승인을 기다리는 Run 이 있어 이름을 바꿀 수 없습니다')
    const list = within(alert).getByRole('list', { name: 'Run 이 끝나길 기다리는 워크스페이스' })
    expect(within(list).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['prod-eks', 'stg-rds'])
  })

  it('shows the server message for an invalid name (422)', async () => {
    update.mockRejectedValue(axiosError(422, '조직 이름은 1~255자여야 합니다.'))
    render(<OrgSettingsTab org={org} />)
    rename('owen-lab')
    expect((await screen.findByRole('alert')).textContent).toContain('조직 이름은 1~255자여야 합니다.')
  })

  it('shows an in-progress rename and blocks another one', () => {
    render(<OrgSettingsTab org={{ ...org, pending_name: 'owen-lab' }} />)
    const status = screen.getByRole('status')
    expect(status.textContent).toContain('owen-infra → owen-lab')
    expect((screen.getByLabelText('새 이름') as HTMLInputElement).disabled).toBe(true)
  })

  it('does not offer renaming to non-admins', () => {
    auth.role = 'operator'
    render(<OrgSettingsTab org={org} />)
    expect(screen.queryByLabelText('새 이름')).toBeNull()
    expect(screen.getByText('조직 이름은 관리자만 바꿀 수 있습니다.')).toBeDefined()
  })
})

// GET /api/v1/org/members 응답 모양 (OrgMemberResponse)
const members: OrgMember[] = [
  { username: 'owen', email: 'owen@example.com', name: 'Owen', org_role: 'owner', user_id: 'u-1' },
  { username: 'mkim', email: 'mkim@example.com', name: '김민지', org_role: 'member', user_id: 'u-2' },
]

describe('OrgMembersTab', () => {
  beforeEach(() => {
    listMembers.mockResolvedValue({ data: members })
  })

  it('changes a role and removes a member after confirming', async () => {
    updateMemberRole.mockResolvedValue({ data: { message: 'ok' } })
    removeMember.mockResolvedValue({ data: null, status: 204 })
    render(<MemoryRouter><OrgMembersTab /></MemoryRouter>)
    fireEvent.change(await screen.findByLabelText('김민지 조직 역할'), { target: { value: 'admin' } })
    // 서버는 경로 값을 user_id 와 비교한다
    await waitFor(() => expect(updateMemberRole).toHaveBeenCalledWith('u-2', 'admin'))

    fireEvent.click(screen.getByRole('button', { name: '김민지 조직에서 빼기' }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '제거' }))
    await waitFor(() => expect(removeMember).toHaveBeenCalledWith('u-2'))
  })

  it('shows why an invite failed', async () => {
    inviteMember.mockRejectedValue(axiosError(404, '해당 이메일의 사용자를 찾을 수 없습니다.'))
    render(<MemoryRouter><OrgMembersTab /></MemoryRouter>)
    fireEvent.click(await screen.findByRole('button', { name: /멤버 초대/ }))
    fireEvent.change(screen.getByLabelText('이메일'), { target: { value: 'nobody@example.com' } })
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '초대' }))
    expect((await screen.findByRole('alert')).textContent).toBe('해당 이메일의 사용자를 찾을 수 없습니다.')
    expect(inviteMember).toHaveBeenCalledWith({ email: 'nobody@example.com', org_role: 'member' })
  })

  it('is read-only for non-admins', async () => {
    auth.role = 'viewer'
    render(<MemoryRouter><OrgMembersTab /></MemoryRouter>)
    expect(await screen.findByText('김민지')).toBeDefined()
    expect(screen.queryByRole('button', { name: /멤버 초대/ })).toBeNull()
    expect(screen.queryByLabelText('김민지 조직 역할')).toBeNull()
    expect(screen.queryByRole('button', { name: /조직에서 빼기/ })).toBeNull()
  })
})
