/**
 * 워크스페이스 목록: 머리 검색(?q=) · 프로젝트 필터(?project=) · 상태 필터 · 정렬 · 표
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import type { Workspace } from '../src/types'

vi.mock('@/lib/format', () => ({
  formatRelativeTime: (d: string) => `relative(${d})`,
}))

const calls: Array<Record<string, unknown>> = []
const listState: { workspaces: Workspace[]; total: number; statusCounts: Record<string, number> } = {
  workspaces: [],
  total: 0,
  statusCounts: {},
}
vi.mock('@/hooks/useWorkspaces', () => ({
  useWorkspaces: (params: Record<string, unknown>) => {
    calls.push(params)
    return {
      workspaces: listState.workspaces,
      total: listState.total,
      statusCounts: listState.statusCounts,
      totalPages: Math.max(1, Math.ceil(listState.total / 20)),
      loading: false,
      error: null,
    }
  },
}))

vi.mock('@/hooks/useProjects', () => ({
  useProjects: () => ({
    projects: [
      { id: 'p-1', name: 'platform-core', description: '', workspace_count: 2 },
      { id: 'p-2', name: 'edge-network', description: '', workspace_count: 1 },
    ],
    loading: false,
  }),
  useProject: (id?: string) => ({ project: id === 'p-1' ? { id: 'p-1', name: 'platform-core' } : null }),
}))

import WorkspacesPage from '../src/pages/WorkspacesPage'

function ws(overrides: Partial<Workspace>): Workspace {
  return {
    id: 'ws-1',
    name: 'prod-eks',
    description: '',
    project_name: 'platform-core',
    vcs_repo_url: 'https://github.com/org/infra-live',
    working_directory: 'stacks/eks',
    vcs_branch: 'main',
    opentofu_version: '1.8.3',
    current_status: 'needs_confirmation',
    created_at: '2024-01-01T00:00:00Z',
    updated_at: '2024-01-05T00:00:00Z',
    ...overrides,
  }
}

function renderPage(path = '/workspaces') {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <WorkspacesPage />
    </MemoryRouter>,
  )
}

const last = () => calls[calls.length - 1]

beforeEach(() => {
  calls.length = 0
  listState.workspaces = [
    ws({}),
    ws({ id: 'ws-2', name: 'zeta-cli', vcs_repo_url: '', current_status: null, updated_at: '2024-01-09T00:00:00Z' }),
  ]
  listState.total = 2
  listState.statusCounts = {}
})

describe('WorkspacesPage', () => {
  it('lists workspaces with source, project, latest run and OpenTofu version', () => {
    renderPage()
    const table = screen.getByRole('table')
    const rows = within(table).getAllByRole('row').slice(1)
    // 최근 활동순이 기본
    expect(rows[0].textContent).toContain('zeta-cli')
    expect(rows[0].textContent).toContain('CLI 기반 · VCS 연결 없음')
    expect(rows[0].textContent).toContain('실행 기록 없음')
    expect(rows[1].textContent).toContain('org/infra-live · stacks/eks · main')
    expect(rows[1].textContent).toContain('platform-core')
    expect(rows[1].textContent).toContain('승인 대기')
    expect(rows[1].textContent).toContain('1.8.3')
    expect(within(rows[1]).getByRole('link').getAttribute('href')).toBe('/workspaces/ws-1')
    expect(screen.getByText('1–2 / 2')).toBeDefined()
  })

  it('sorts by name when asked', () => {
    renderPage()
    fireEvent.change(screen.getByRole('combobox', { name: /정렬/ }), { target: { value: 'name' } })
    const rows = within(screen.getByRole('table')).getAllByRole('row').slice(1)
    expect(rows[0].textContent).toContain('prod-eks')
    expect(rows[1].textContent).toContain('zeta-cli')
  })

  it('uses the header search (?q=) as the name filter', () => {
    renderPage('/workspaces?q=prod')
    expect((screen.getByRole('searchbox', { name: '이름으로 필터' }) as HTMLInputElement).value).toBe('prod')
    expect(last().name).toBe('prod')
  })

  it('uses ?project= as the project filter', () => {
    renderPage('/workspaces?project=p-1')
    expect(last().projectId).toBe('p-1')
    expect((screen.getByRole('combobox', { name: /프로젝트/ }) as HTMLSelectElement).value).toBe('p-1')
    fireEvent.change(screen.getByRole('combobox', { name: /프로젝트/ }), { target: { value: '' } })
    expect(last().projectId).toBeUndefined()
  })

  it('filters by the latest run status', () => {
    renderPage()
    const group = screen.getByRole('group', { name: '상태 필터' })
    const failed = within(group).getByRole('button', { name: /실패/ })
    fireEvent.click(failed)
    expect(failed.getAttribute('aria-pressed')).toBe('true')
    expect(last().status).toBe('failed')
    fireEvent.click(within(group).getByRole('button', { name: /미실행/ }))
    expect(last().status).toBe('idle')
    fireEvent.click(within(group).getByRole('button', { name: /전체/ }))
    expect(last().status).toBeUndefined()
  })

  it('says when no workspace matches the filters', () => {
    listState.workspaces = []
    listState.total = 0
    renderPage('/workspaces?q=nothing')
    expect(screen.getByText('조건에 맞는 워크스페이스가 없습니다.')).toBeDefined()
  })

  it('shows the latest run changes and a lock on locked workspaces', () => {
    listState.workspaces = [
      ws({
        locked: true,
        latest_run: {
          id: 'run-1', status: 'needs_confirmation', operation: 'plan',
          resources_to_add: 2, resources_to_change: 1, resources_to_destroy: 1,
        },
      }),
      ws({
        id: 'ws-2', name: 'quiet', current_status: 'completed', updated_at: '2024-01-09T00:00:00Z',
        latest_run: {
          id: 'run-2', status: 'completed', operation: 'plan',
          resources_to_add: 0, resources_to_change: 0, resources_to_destroy: 0,
        },
      }),
    ]
    renderPage()
    expect(screen.getByLabelText('추가 2, 변경 1, 삭제 1').textContent).toBe('+2~1−1')
    expect(screen.getByText('변경 없음')).toBeDefined()
    expect(screen.getAllByRole('img', { name: '잠김' })).toHaveLength(1)
  })

  it('shows counts on the status chips and filters locked workspaces', () => {
    listState.statusCounts = { all: 5, needs_confirmation: 2, failed: 1, idle: 2, locked: 1 }
    renderPage()
    const group = screen.getByRole('group', { name: '상태 필터' })
    expect(within(group).getByRole('button', { name: /전체/ }).textContent).toContain('5')
    expect(within(group).getByRole('button', { name: /승인 대기/ }).textContent).toContain('2')
    expect(within(group).getByRole('button', { name: /정책 차단/ }).textContent).toContain('0')
    const locked = within(group).getByRole('button', { name: /잠김/ })
    fireEvent.click(locked)
    expect(last().locked).toBe(true)
    expect(last().status).toBeUndefined()
  })

  it('hides the locked chip when the lock service did not answer', () => {
    listState.statusCounts = { all: 2, idle: 2 }
    renderPage()
    const group = screen.getByRole('group', { name: '상태 필터' })
    expect(within(group).queryByRole('button', { name: /잠김/ })).toBeNull()
  })
})
