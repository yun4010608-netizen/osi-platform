/**
 * Run 상세 부품: 리소스 변경 줄 · 정책 검사 카드 · 승인 카드
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import type { Run } from '../src/types'

const approve = vi.fn()
const discard = vi.fn()
vi.mock('@/services/run-api', () => ({
  runApi: {
    approve: (...a: unknown[]) => approve(...a),
    discard: (...a: unknown[]) => discard(...a),
  },
}))

const perms: { approve: boolean } = { approve: true }
// 승인 카드는 내가 이미 승인했는지 보려고 현재 사용자를 읽는다
vi.mock('@/hooks/useAuth', () => ({ useAuth: () => ({ user: { username: 'tester' } }) }))
vi.mock('@/contexts/OsiAuthContext', () => ({
  useOsiAuth: () => ({ hasPermission: () => perms.approve }),
}))

import { ResourceChangeCard } from '../src/components/run/ResourceChangeCard'
import { PolicyResultPanel } from '../src/components/run/PolicyResultPanel'
import { ApprovalPanel } from '../src/components/run/ApprovalPanel'

function run(overrides: Partial<Run> = {}): Run {
  return {
    id: 'run-1',
    workspace_id: 'ws-1',
    operation: 'plan',
    status: 'needs_confirmation',
    triggered_by: 'ui',
    created_at: '2024-01-10T12:00:00Z',
    ...overrides,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  perms.approve = true
})

describe('ResourceChangeCard', () => {
  it('shows sign, address and action, and expands to compare attributes', () => {
    render(
      <ResourceChangeCard
        change={{
          address: 'aws_eks_node_group.default',
          type: 'aws_eks_node_group',
          name: 'default',
          action: 'replace',
          is_security_sensitive: true,
          attribute_changes: [
            { attribute: 'instance_types', old_value: ['m6g.xlarge'], new_value: ['m7g.xlarge'] },
            { attribute: 'arn', old_value: 'arn:old', new_value: null, is_computed: true },
            { attribute: 'password', old_value: 'a', new_value: 'b', is_sensitive: true },
          ],
        }}
      />,
    )
    const toggle = screen.getByRole('button', { name: /aws_eks_node_group\.default/ })
    expect(toggle.textContent).toContain('±')
    expect(toggle.textContent).toContain('교체')
    expect(toggle.textContent).toContain('보안 민감')
    expect(toggle.getAttribute('aria-expanded')).toBe('false')

    fireEvent.click(toggle)
    expect(toggle.getAttribute('aria-expanded')).toBe('true')
    const table = screen.getByRole('table')
    expect(within(table).getAllByRole('columnheader').map((h) => h.textContent)).toEqual(['속성', '현재', '변경 후'])
    expect(table.textContent).toContain('m7g.xlarge')
    expect(table.textContent).toContain('(Apply 후 확정)')
    expect(table.textContent).toContain('(민감 값)')
    expect(table.textContent).not.toContain('"a"')
  })

  it('is a plain row without attributes', () => {
    render(<ResourceChangeCard change={{ address: 'aws_s3_bucket.logs', type: 'aws_s3_bucket', name: 'logs', action: 'create' }} />)
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByText('추가')).toBeDefined()
  })
})

describe('PolicyResultPanel', () => {
  it('lists violations first and counts the rest as passed', () => {
    render(
      <PolicyResultPanel
        run={run({
          policy_status: 'warned',
          policy_result: JSON.stringify({
            status: 'warned',
            evaluated: 4,
            violations: [{ policy_id: 'p1', policy_name: 'restrict-instance-types', enforcement_level: 'advisory', messages: ['m7g.xlarge 는 승인 목록에 없습니다'] }],
          }),
        })}
      />,
    )
    const card = screen.getByRole('region', { name: '정책 검사' })
    expect(within(card).getByText('경고 1')).toBeDefined()
    expect(within(card).getByText('restrict-instance-types')).toBeDefined()
    expect(within(card).getByText('권고')).toBeDefined()
    expect(card.textContent).toContain('나머지 3개 정책 통과')
  })

  it('explains a mandatory block', () => {
    render(
      <PolicyResultPanel
        run={run({
          policy_status: 'blocked',
          policy_result: JSON.stringify({
            status: 'blocked',
            evaluated: 1,
            violations: [{ policy_id: 'p2', policy_name: 'no-public-ingress', enforcement_level: 'mandatory', messages: ['0.0.0.0/0 금지'] }],
          }),
        })}
      />,
    )
    expect(screen.getByText('필수 정책 위반으로 이 Plan 의 Apply 가 차단되었습니다.')).toBeDefined()
    expect(screen.getByText('필수')).toBeDefined()
  })
})

describe('ApprovalPanel', () => {
  it('approves and applies', async () => {
    approve.mockResolvedValue({})
    const onApproved = vi.fn()
    render(<ApprovalPanel run={run({ plan_summary: { additions: 2, changes: 1, destructions: 0 } })} onApproved={onApproved} />)
    expect(screen.getByRole('heading', { name: 'Apply 승인이 필요합니다' })).toBeDefined()
    fireEvent.click(screen.getByRole('button', { name: '승인하고 Apply' }))
    await waitFor(() => expect(onApproved).toHaveBeenCalled())
    expect(approve).toHaveBeenCalledWith('run-1')
  })

  it('discards the plan and shows a failure', async () => {
    discard.mockRejectedValue(new Error('boom'))
    render(<ApprovalPanel run={run()} onApproved={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'Plan 폐기' }))
    // 한 번 더 묻는다
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Plan 폐기' }))
    await waitFor(() => expect(screen.getByRole('alert')).toBeDefined())
    expect(discard).toHaveBeenCalledWith('run-1')
  })

  it('says so without approval permission', () => {
    perms.approve = false
    render(<ApprovalPanel run={run()} onApproved={vi.fn()} />)
    expect(screen.getByText('승인 권한이 없습니다.')).toBeDefined()
    expect(screen.queryByRole('button', { name: '승인하고 Apply' })).toBeNull()
  })

  it('uses Destroy wording for destroy runs', () => {
    render(<ApprovalPanel run={run({ operation: 'destroy' })} onApproved={vi.fn()} />)
    expect(screen.getByRole('button', { name: '승인하고 Destroy' })).toBeDefined()
  })
})
