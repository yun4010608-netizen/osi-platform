/**
 * 개요: 주요 지표 · 확인이 필요한 Run · 최근 Run 표
 */
import { describe, it, expect, vi } from 'vitest'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import type { Run, Workspace } from '../src/types'

vi.mock('@/lib/format', () => ({
  formatRelativeTime: (d: string) => `relative(${d})`,
}))

import { StatsOverview } from '../src/components/dashboard/StatsOverview'
import { AttentionRuns } from '../src/components/dashboard/AttentionRuns'
import { RecentActivity } from '../src/components/dashboard/RecentActivity'

function run(overrides: Partial<Run> = {}): Run {
  return {
    id: 'run-1',
    workspace_id: 'ws-1',
    workspace_name: 'prod-eks',
    operation: 'plan',
    status: 'completed',
    triggered_by: 'ui',
    created_at: new Date().toISOString(),
    ...overrides,
  }
}

function ws(overrides: Partial<Workspace> = {}): Workspace {
  return { id: 'ws-1', name: 'prod-eks', description: '', created_at: '', updated_at: '', ...overrides }
}

describe('StatsOverview', () => {
  it('counts running, waiting and the success rate of recent runs', () => {
    const runs = [
      run({ id: 'a', status: 'running' }),
      run({ id: 'b', status: 'queued' }),
      run({ id: 'c', status: 'needs_confirmation', created_at: '2024-01-01T00:00:00Z' }),
      run({ id: 'd', status: 'completed' }),
      run({ id: 'e', status: 'completed' }),
      run({ id: 'f', status: 'completed' }),
      run({ id: 'g', status: 'failed' }),
    ]
    render(<MemoryRouter><StatsOverview workspaces={[ws(), ws({ id: 'ws-2', current_status: 'failed' })]} total={12} runs={runs} /></MemoryRouter>)
    const stats = screen.getByRole('region', { name: '주요 지표' })
    expect(stats.textContent).toContain('실행 중인 Run1대기 1')
    expect(stats.textContent).toContain('승인 대기1가장 오래된 요청 relative(2024-01-01T00:00:00Z)')
    expect(stats.textContent).toContain('75.0%')
    expect(stats.textContent).toContain('3 완료 · 1 실패 (최근 7개)')
    expect(stats.textContent).toContain('워크스페이스12')
    expect(stats.textContent).toContain('마지막 Run 실패 1')
  })

  it('does not invent a success rate without finished runs', () => {
    render(<MemoryRouter><StatsOverview workspaces={[]} runs={[]} /></MemoryRouter>)
    expect(screen.getByText('—')).toBeDefined()
    expect(screen.getByText('기다리는 요청 없음')).toBeDefined()
  })
})

describe('AttentionRuns', () => {
  it('lists runs that need a person with the right action', () => {
    render(
      <MemoryRouter>
        <AttentionRuns
          runs={[
            run({ id: 'r-ok' }),
            run({ id: 'r-wait', status: 'needs_confirmation', plan_summary: { additions: 2, changes: 1, destructions: 0 } }),
            run({ id: 'r-pol', status: 'policy_blocked' }),
          ]}
        />
      </MemoryRouter>,
    )
    const section = screen.getByRole('region', { name: /확인이 필요한 Run/ })
    expect(within(section).queryByText('r-ok')).toBeNull()
    expect(within(section).getByRole('link', { name: '검토' }).getAttribute('href')).toBe('/runs/r-wait')
    expect(within(section).getByRole('link', { name: '결과 보기' }).getAttribute('href')).toBe('/runs/r-pol')
    expect(within(section).getByLabelText('추가 2, 변경 1, 삭제 0')).toBeDefined()
  })

  it('says when nothing needs attention', () => {
    render(
      <MemoryRouter>
        <AttentionRuns runs={[run()]} />
      </MemoryRouter>,
    )
    expect(screen.getByText('지금 확인할 Run 이 없습니다.')).toBeDefined()
  })
})

describe('RecentActivity', () => {
  it('shows run, operation, status, changes, trigger and time per row', () => {
    render(
      <MemoryRouter>
        <RecentActivity
          loading={false}
          runs={[run({ id: 'r-1', operation: 'apply', triggered_by: 'vcs', vcs_metadata: { commit_sha: 'a', commit_message: 'm', sender_username: 'jlee' }, plan_summary: { additions: 0, changes: 0, destructions: 0 } })]}
        />
      </MemoryRouter>,
    )
    const table = screen.getByRole('table')
    const headers = within(table).getAllByRole('columnheader').map((h) => h.textContent)
    expect(headers).toEqual(['Run', '작업', '상태', '변경', '트리거', '시간'])
    const row = within(table).getAllByRole('row')[1]
    expect(within(row).getByRole('link').getAttribute('href')).toBe('/runs/r-1')
    expect(row.textContent).toContain('prod-eks')
    expect(row.textContent).toContain('Apply')
    expect(row.textContent).toContain('완료')
    expect(row.textContent).toContain('변경 없음')
    expect(row.textContent).toContain('VCS · jlee')
  })

  it('pages ten rows at a time', () => {
    const runs = Array.from({ length: 23 }, (_, i) => run({ id: `r-${i}` }))
    render(
      <MemoryRouter>
        <RecentActivity loading={false} runs={runs} />
      </MemoryRouter>,
    )
    expect(screen.getAllByRole('row')).toHaveLength(11)
    expect(screen.getByText('1 / 3')).toBeDefined()
    fireEvent.click(screen.getByRole('button', { name: '다음 페이지' }))
    expect(screen.getByText('2 / 3')).toBeDefined()
    expect(screen.getByText('r-10')).toBeDefined()
  })

  it('says when there is no activity', () => {
    render(
      <MemoryRouter>
        <RecentActivity loading={false} runs={[]} />
      </MemoryRouter>,
    )
    expect(screen.getByText('최근 활동이 없습니다.')).toBeDefined()
  })
})

describe('개요: 데이터가 없으면 안심시키지 않는다', () => {
  it('받기 전이나 받지 못하면 수를 — 로 두고 "모두 정상"이라 하지 않는다', () => {
    render(<MemoryRouter><StatsOverview workspaces={[]} total={0} runs={[]} runsKnown={false} workspacesKnown={false} /></MemoryRouter>)
    const stats = screen.getByRole('region', { name: '주요 지표' })
    expect(within(stats).getAllByText('—').length).toBe(4)
    expect(within(stats).queryByText('모두 정상')).toBeNull()
    expect(within(stats).queryByText('기다리는 요청 없음')).toBeNull()
  })

  it('Run 을 받지 못하면 확인할 Run 이 없다고 하지 않는다', () => {
    render(<MemoryRouter><AttentionRuns runs={[]} failed /></MemoryRouter>)
    expect(screen.queryByText('지금 확인할 Run 이 없습니다.')).toBeNull()
    expect(screen.getByText(/불러오지 못해 확인할 Run 이 있는지 모릅니다/)).toBeTruthy()
  })
})
