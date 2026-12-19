import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import type { Workspace } from '@/types'

/**
 * 워크스페이스 적용 · 승인 설정: 자동 적용은 Run 을 만들 수 있는 사람이, 승인 필수·승인 수는 관리자만 바꾼다
 * (operator 가 스스로 승인 요건을 끄지 못하게). 저장은 바뀐 부분만 보낸다.
 */

globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown

let permissions = new Set<string>()

vi.mock('react-router-dom', () => ({ useNavigate: () => vi.fn() }))
vi.mock('@/contexts/OsiAuthContext', () => ({
  useOsiAuth: () => ({ hasPermission: (p: string) => permissions.has(p) }),
}))
vi.mock('@/hooks/useVCSProviders', () => ({ useVCSProviders: () => ({ providers: [], loading: false }) }))
vi.mock('@/services/admin-api', () => ({ adminApi: { getVCSProviderRepos: vi.fn() } }))

const mockUpdateApproval = vi.fn()
const mockUpdateTrigger = vi.fn()
vi.mock('@/services/workspace-api', () => ({
  workspaceApi: {
    update: vi.fn(),
    delete: vi.fn(),
    updateApprovalSettings: (...args: unknown[]) => mockUpdateApproval(...args),
    updateVCSTrigger: (...args: unknown[]) => mockUpdateTrigger(...args),
  },
}))
vi.mock('@/services/project-api', () => ({
  projectApi: { list: vi.fn().mockResolvedValue({ data: { projects: [] } }) },
}))
vi.mock('@/services/lock-api', () => ({
  lockApi: { getStatus: vi.fn().mockResolvedValue({ data: { locked: false } }), forceUnlock: vi.fn() },
}))

import { WorkspaceSettings } from '../src/components/workspace/WorkspaceSettings'

const workspace: Workspace = {
  id: 'ws-1',
  name: 'ws',
  description: '',
  approval_required: true,
  required_approvals: 2,
  created_at: '2026-10-17T00:00:00Z',
  updated_at: '2026-10-17T00:00:00Z',
}

describe('승인 설정', () => {
  beforeEach(() => {
    mockUpdateApproval.mockReset()
    mockUpdateTrigger.mockReset()
  })

  it('관리자는 필요한 승인 수를 바꿔 저장한다', async () => {
    permissions = new Set(['workspace:update', 'workspace:manage_approvals'])
    mockUpdateApproval.mockResolvedValue({ data: workspace })
    render(<WorkspaceSettings workspace={workspace} />)

    const count = screen.getByLabelText('필요한 승인 수') as HTMLInputElement
    expect(count.value).toBe('2')
    fireEvent.change(count, { target: { value: '3' } })
    fireEvent.click(screen.getByRole('button', { name: '저장' }))

    await waitFor(() =>
      expect(mockUpdateApproval).toHaveBeenCalledWith('ws-1', { approval_required: true, required_approvals: 3 }),
    )
    expect(await screen.findByText('적용 · 승인 설정을 저장했습니다.')).toBeTruthy()
    expect(mockUpdateTrigger).not.toHaveBeenCalled()  // 자동 적용은 바꾸지 않았다
  })

  it('operator 는 승인 요건을 바꿀 수 없고, 자동 적용만 바꾼다', async () => {
    permissions = new Set(['workspace:update'])
    mockUpdateTrigger.mockResolvedValue({ data: {} })
    render(<WorkspaceSettings workspace={{ ...workspace, approval_required: false }} />)

    expect((screen.getByLabelText('필요한 승인 수') as HTMLInputElement).disabled).toBe(true)
    expect(screen.getByRole('switch', { name: '승인 필수' })).toHaveProperty('disabled', true)
    expect(screen.getByText('승인 필수와 승인 수는 관리자만 바꿀 수 있습니다.')).toBeTruthy()

    const save = screen.getByRole('button', { name: '저장' })
    expect(save).toHaveProperty('disabled', true)  // 바뀐 것이 없다
    fireEvent.click(screen.getByRole('radio', { name: /전체 자동/ }))
    fireEvent.click(save)
    await waitFor(() => expect(mockUpdateTrigger).toHaveBeenCalledWith('ws-1', { auto_apply_mode: 'all' }))
    expect(mockUpdateApproval).not.toHaveBeenCalled()
  })

  it('승인 필수면 자동 적용이 일어나지 않는다고 알린다', () => {
    permissions = new Set(['workspace:update', 'workspace:manage_approvals'])
    render(<WorkspaceSettings workspace={{ ...workspace, auto_apply_mode: 'all' }} />)
    expect(screen.getByText(/승인 필수가 켜져 있어 자동 적용은 일어나지 않습니다/)).toBeTruthy()
  })

  it('승인 수는 1~10 으로 막는다', () => {
    permissions = new Set(['workspace:update', 'workspace:manage_approvals'])
    render(<WorkspaceSettings workspace={workspace} />)
    const count = screen.getByLabelText('필요한 승인 수') as HTMLInputElement
    fireEvent.change(count, { target: { value: '99' } })
    expect(count.value).toBe('10')
    fireEvent.change(count, { target: { value: '0' } })
    expect(count.value).toBe('1')
  })
})
