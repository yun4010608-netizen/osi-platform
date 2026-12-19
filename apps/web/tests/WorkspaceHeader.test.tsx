import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import type { Workspace } from '@/types'

/**
 * 권한이 없는 사람에게는 Run 실행·강제 잠금 해제를 막는다 (서버가 403 을 주기 전에 화면에서).
 */

const mockLockStatus = vi.fn()
vi.mock('@/services/lock-api', () => ({
  lockApi: {
    getStatus: (...a: unknown[]) => mockLockStatus(...a),
    forceUnlock: vi.fn(),
  },
}))
vi.mock('@/services/state-api', () => ({
  stateApi: { listResources: () => Promise.resolve({ data: { resource_count: 1 } }) },
}))
vi.mock('@/hooks/use-toast', () => ({ useToast: () => ({ toast: vi.fn() }) }))
vi.mock('@/components/workspace/NewRunDialog', () => ({ NewRunDialog: () => null }))
vi.mock('@/components/workspace/DestroyRunDialog', () => ({ DestroyRunDialog: () => null }))
let granted: string[] = []
vi.mock('@/contexts/OsiAuthContext', () => ({
  useOsiAuth: () => ({ hasPermission: (p: string) => granted.includes(p) }),
}))

import { WorkspaceHeader } from '../src/components/workspace/WorkspaceHeader'

const workspace = { id: 'ws-1', name: 'aws-root-global-budgets' } as Workspace

function renderHeader() {
  return render(
    <MemoryRouter>
      <WorkspaceHeader workspace={workspace} currentTab="overview" />
    </MemoryRouter>,
  )
}

describe('WorkspaceHeader 권한', () => {
  beforeEach(() => {
    mockLockStatus.mockReset()
    mockLockStatus.mockResolvedValue({ data: { locked: true, lock_info: { run_id: 'run-1' } } })
  })

  it('viewer 는 Run 을 실행할 수 없고 강제 잠금 해제 버튼도 없다', async () => {
    granted = []
    renderHeader()

    expect(await screen.findByText(/잠김/)).toBeTruthy()
    const run = screen.getByRole('button', { name: /Run 실행/ })
    expect(run).toHaveProperty('disabled', true)
    expect(run.getAttribute('title')).toContain('권한')
    expect(screen.getByRole('button', { name: '다른 Run 유형: Destroy Plan' })).toHaveProperty('disabled', true)
    expect(screen.queryByRole('button', { name: /강제 잠금 해제/ })).toBeNull()
  })

  it('권한이 있으면 Run 실행과 강제 잠금 해제를 쓸 수 있다', async () => {
    granted = ['run:create', 'lock:force_unlock']
    renderHeader()

    expect(await screen.findByRole('button', { name: /강제 잠금 해제/ })).toBeTruthy()
    expect(screen.getByRole('button', { name: /Run 실행/ })).toHaveProperty('disabled', false)
  })
})
