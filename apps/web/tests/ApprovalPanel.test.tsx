import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import type { Run, Workspace } from '@/types'

/**
 * 다중 승인: 승인 현황(n/m)과 승인한 사람을 보여 주고, 표가 모자라면 기록만 하고 apply 하지 않는다.
 */

const mockApprove = vi.fn()
const mockApprovals = vi.fn()
vi.mock('@/services/run-api', () => ({
  runApi: {
    approve: (...a: unknown[]) => mockApprove(...a),
    approvals: (...a: unknown[]) => mockApprovals(...a),
    discard: vi.fn(),
  },
}))
vi.mock('@/contexts/OsiAuthContext', () => ({ useOsiAuth: () => ({ hasPermission: () => true }) }))
let currentUser = 'bob'
vi.mock('@/hooks/useAuth', () => ({ useAuth: () => ({ user: { username: currentUser } }) }))

import { ApprovalPanel } from '../src/components/run/ApprovalPanel'

const run = { id: 'run-1', status: 'needs_confirmation', operation: 'plan' } as Run
const workspace = { id: 'ws', approval_required: true, required_approvals: 2 } as Workspace
const vote = (who: string) => ({ id: `ap-${who}`, run_id: 'run-1', approver_id: who, status: 'approved', responded_at: null })

describe('ApprovalPanel 다중 승인', () => {
  beforeEach(() => {
    mockApprove.mockReset()
    mockApprovals.mockReset()
    currentUser = 'bob'
  })

  it('승인 현황과 승인한 사람을 보여 준다', async () => {
    mockApprovals.mockResolvedValue({ data: { approvals: [vote('alice')] } })
    render(<ApprovalPanel run={run} workspace={workspace} onApproved={vi.fn()} />)

    expect(await screen.findByText('alice')).toBeTruthy()
    expect(screen.getByText('1/2')).toBeTruthy()
    expect(screen.getByRole('button', { name: '승인하고 Apply' })).toBeTruthy()  // 내 표가 마지막
  })

  it('표가 모자라면 기록만 하고 apply 하지 않는다', async () => {
    mockApprovals.mockResolvedValueOnce({ data: { approvals: [] } }).mockResolvedValue({ data: { approvals: [vote('bob')] } })
    mockApprove.mockResolvedValue({ data: { run_id: 'run-1', status: 'needs_confirmation', approved: false, approvals: 1, required_approvals: 2 } })
    const onApproved = vi.fn()
    render(<ApprovalPanel run={run} workspace={workspace} onApproved={onApproved} />)

    fireEvent.click(await screen.findByRole('button', { name: '승인 (1/2)' }))

    expect(await screen.findByText(/승인을 기록했습니다 \(1\/2\)/)).toBeTruthy()
    expect(onApproved).not.toHaveBeenCalled()
    await waitFor(() => expect(screen.getByRole('button', { name: '이미 승인했습니다' })).toHaveProperty('disabled', true))
  })

  it('승인 필수가 아니면 예전처럼 바로 적용한다', async () => {
    mockApprove.mockResolvedValue({ data: { run_id: 'run-1', status: 'applying', approved: true } })
    const onApproved = vi.fn()
    render(<ApprovalPanel run={run} onApproved={onApproved} />)

    fireEvent.click(screen.getByRole('button', { name: '승인하고 Apply' }))
    await waitFor(() => expect(onApproved).toHaveBeenCalled())
    expect(mockApprovals).not.toHaveBeenCalled()
    expect(screen.queryByLabelText('승인 현황')).toBeNull()
  })
})

describe('ApprovalPanel 삭제 확인', () => {
  beforeEach(() => {
    mockApprove.mockReset()
    mockApprovals.mockReset()
  })

  const destroying = {
    ...run,
    plan_summary: {
      additions: 0,
      changes: 0,
      destructions: 2,
      resources: [
        { address: 'aws_iam_role.a', action: 'delete' },
        { address: 'aws_iam_role.b', action: 'delete' },
      ],
    },
  } as Run

  it('지우는 리소스를 보여 주고, 확인해야 승인할 수 있다', async () => {
    mockApprove.mockResolvedValue({ data: { run_id: 'run-1', status: 'applying', approved: true } })
    const onApproved = vi.fn()
    render(<ApprovalPanel run={destroying} onApproved={onApproved} />)

    expect(screen.getByText('aws_iam_role.a')).toBeTruthy()
    const approve = screen.getByRole('button', { name: '승인하고 Apply' })
    expect(approve).toHaveProperty('disabled', true)

    fireEvent.click(screen.getByLabelText('삭제 2개를 확인했습니다'))
    expect(approve).toHaveProperty('disabled', false)
    fireEvent.click(approve)
    await waitFor(() => expect(onApproved).toHaveBeenCalled())
  })

  it('지우는 것이 없으면 확인 없이 승인한다', () => {
    render(<ApprovalPanel run={{ ...run, plan_summary: { additions: 1, changes: 0, destructions: 0 } } as Run} onApproved={vi.fn()} />)
    expect(screen.queryByLabelText(/삭제 .*개를 확인했습니다/)).toBeNull()
    expect(screen.getByRole('button', { name: '승인하고 Apply' })).toHaveProperty('disabled', false)
  })
})
