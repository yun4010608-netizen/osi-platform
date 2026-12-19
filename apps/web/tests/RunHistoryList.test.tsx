/**
 * 워크스페이스 Runs 탭: 진행 중인 Run · 상태 필터 · 검색 · 줄 내용 · 페이지
 */
import { describe, it, expect, vi } from 'vitest'
import { fireEvent, render, screen, within } from '@testing-library/react'
import type { Run } from '../src/types'

vi.mock('@/lib/format', () => ({
  formatRelativeTime: (d: string) => `relative(${d})`,
}))

import { RunHistory } from '../src/components/workspace/RunHistory'

function run(overrides: Partial<Run> = {}): Run {
  return {
    id: 'run-1',
    workspace_id: 'ws-1',
    operation: 'plan',
    status: 'completed',
    triggered_by: 'ui',
    created_at: '2024-01-10T12:00:00Z',
    ...overrides,
  }
}

const runs: Run[] = [
  run({ id: 'run-wait', status: 'needs_confirmation', triggered_by: 'vcs', vcs_metadata: { commit_sha: 'a1b2c3d4e5', commit_message: 'feat: bump nodes', sender_username: 'jlee', source_branch: 'main' } }),
  run({ id: 'run-pr', is_speculative: true, triggered_by: 'vcs', vcs_metadata: { commit_sha: 'ffff000', commit_message: 'chore: provider', sender_username: 'mkim', pr_number: 204 } }),
  run({ id: 'run-fail', status: 'failed', plan_summary: { additions: 1, changes: 0, destructions: 2 } }),
  run({ id: 'run-apply-child', operation: 'apply', plan_run_id: 'run-x' }),
]

function renderHistory(onSelectRun = vi.fn(), props: Partial<Parameters<typeof RunHistory>[0]> = {}) {
  render(
    <RunHistory runs={runs} loading={false} total={3} page={1} totalPages={1} onPageChange={vi.fn()} onSelectRun={onSelectRun} {...props} />,
  )
  return onSelectRun
}

describe('RunHistory', () => {
  it('pins the unfinished run on top with its stages', () => {
    const onSelect = renderHistory()
    const current = screen.getByRole('region', { name: '진행 중인 Run' })
    expect(within(current).getByText('feat: bump nodes')).toBeDefined()
    expect(within(current).getByRole('list', { name: 'Run 단계' })).toBeDefined()
    fireEvent.click(within(current).getByRole('button', { name: '검토하고 승인' }))
    expect(onSelect).toHaveBeenCalledWith('run-wait')
  })

  it('shows commit, branch @ sha, trigger and PR per row and hides apply-only child runs', () => {
    renderHistory()
    const list = screen.getByRole('region', { name: /Run 기록/ })
    const rows = within(list).getAllByRole('listitem')
    expect(rows).toHaveLength(3)
    expect(rows[0].textContent).toContain('main @ a1b2c3d')
    expect(rows[0].textContent).toContain('VCS · jlee')
    expect(rows[1].textContent).toContain('Speculative Plan')
    expect(rows[1].textContent).toContain('PR #204')
    expect(within(rows[2]).getByLabelText('추가 1, 변경 0, 삭제 2')).toBeDefined()
    expect(list.textContent).not.toContain('run-apply-child')
  })

  it('filters by status and searches by commit message', () => {
    renderHistory()
    const group = screen.getByRole('group', { name: '상태 필터' })
    fireEvent.click(within(group).getByRole('button', { name: /실패/ }))
    let rows = within(screen.getByRole('region', { name: /Run 기록/ })).getAllByRole('listitem')
    expect(rows).toHaveLength(1)
    expect(rows[0].textContent).toContain('run-fail')

    fireEvent.click(within(group).getByRole('button', { name: /전체/ }))
    fireEvent.change(screen.getByRole('searchbox', { name: 'Run 검색' }), { target: { value: 'provider' } })
    rows = within(screen.getByRole('region', { name: /Run 기록/ })).getAllByRole('listitem')
    expect(rows).toHaveLength(1)
    expect(rows[0].textContent).toContain('run-pr')
  })

  it('opens a run when its row is clicked', () => {
    const onSelect = renderHistory()
    fireEvent.click(screen.getByRole('button', { name: /run-fail/ }))
    expect(onSelect).toHaveBeenCalledWith('run-fail')
  })

  it('pages through runs', () => {
    const onPageChange = vi.fn()
    render(<RunHistory runs={runs} loading={false} total={45} page={2} totalPages={3} onPageChange={onPageChange} />)
    expect(screen.getByText('21–40 / 45')).toBeDefined()
    fireEvent.click(screen.getByRole('button', { name: '다음' }))
    expect(onPageChange).toHaveBeenCalledWith(3)
  })

  it('says when there is no run yet', () => {
    render(<RunHistory runs={[]} loading={false} total={0} page={1} totalPages={1} onPageChange={vi.fn()} />)
    expect(screen.getByText('실행 기록이 없습니다.')).toBeDefined()
  })
})
