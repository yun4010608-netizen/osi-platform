/**
 * 프로젝트: 목록 카드 · 상세(프로젝트 목록 · 탭 개수) · 팀 접근(게이트 추가 · 제거 · 레벨 표)
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import type { Project } from '../src/types'

const projects: Project[] = [
  { id: 'p-1', organization_id: 'o', name: 'platform-core', default_role_arn: null, workspace_count: 12, team_count: 2, tags: ['prod'], created_at: '', updated_at: '' },
  { id: 'p-2', organization_id: 'o', name: 'edge-network', default_role_arn: null, workspace_count: 3, team_count: 1, tags: [], created_at: '', updated_at: '' },
]

vi.mock('@/hooks/useProjects', () => ({
  useProjects: () => ({ projects, loading: false, error: null, refetch: vi.fn() }),
  useProject: (id?: string) => ({ project: projects.find((p) => p.id === id) ?? null, loading: false, error: null }),
}))

vi.mock('@/contexts/OsiAuthContext', () => ({
  useOsiAuth: () => ({ hasPermission: () => true, userRole: 'administrator' }),
}))
vi.mock('@/hooks/useAuth', () => ({ useAuth: () => ({ user: { teams: [] } }) }))

vi.mock('@/hooks/useTeams', () => ({
  useTeams: () => ({
    teams: [
      { id: 't-1', name: 'sre' },
      { id: 't-2', name: 'auditors' },
    ],
    loading: false,
  }),
}))

const listTeams = vi.fn()
const assignTeam = vi.fn()
const removeTeam = vi.fn()
vi.mock('@/services/project-api', () => ({
  projectApi: {
    listTeams: (...a: unknown[]) => listTeams(...a),
    assignTeam: (...a: unknown[]) => assignTeam(...a),
    removeTeam: (...a: unknown[]) => removeTeam(...a),
    listWorkspaces: vi.fn().mockResolvedValue({ data: [] }),
  },
}))

vi.mock('@/components/project/CreateProjectDialog', () => ({ CreateProjectDialog: () => null }))

import ProjectsPage from '../src/pages/ProjectsPage'
import ProjectDetailPage from '../src/pages/ProjectDetailPage'
import { ProjectTeamsTab } from '../src/components/project/ProjectTeamsTab'

beforeEach(() => {
  vi.clearAllMocks()
  listTeams.mockResolvedValue({
    data: { total: 1, items: [{ id: 'a-1', project_id: 'p-1', team_id: 't-1', team_name: 'sre', access_level: 'read', created_at: '', updated_at: '' }] },
  })
  assignTeam.mockResolvedValue({})
  removeTeam.mockResolvedValue({})
})

describe('ProjectsPage', () => {
  it('shows a card per project linking to its page', () => {
    render(<MemoryRouter><ProjectsPage /></MemoryRouter>)
    const list = screen.getByRole('list', { name: '프로젝트 목록' })
    const first = within(list).getAllByRole('link')[0]
    expect(first.getAttribute('href')).toBe('/projects/p-1')
    expect(first.textContent).toContain('워크스페이스 12')
    expect(first.textContent).toContain('prod')
    expect(screen.getByRole('button', { name: /새 프로젝트/ })).toBeDefined()
  })
})

describe('ProjectDetailPage', () => {
  function renderDetail(path: string) {
    return render(
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/projects/:id" element={<ProjectDetailPage />} />
        </Routes>
      </MemoryRouter>,
    )
  }

  it('lists projects on the side and marks the current one', () => {
    renderDetail('/projects/p-1')
    const nav = screen.getByRole('navigation', { name: '프로젝트 목록' })
    expect(within(nav).getByRole('link', { name: /platform-core/ }).getAttribute('aria-current')).toBe('page')
    expect(screen.getByRole('heading', { level: 1, name: 'platform-core' })).toBeDefined()
  })

  it('shows counts on the workspace and team tabs', () => {
    renderDetail('/projects/p-1?tab=teams')
    const tabs = screen.getByRole('navigation', { name: '프로젝트 탭' })
    expect(within(tabs).getByRole('link', { name: '워크스페이스 12' })).toBeDefined()
    expect(within(tabs).getByRole('link', { name: '팀 접근 2' }).getAttribute('aria-current')).toBe('page')
  })
})

describe('ProjectTeamsTab', () => {
  function renderTab() {
    return render(<MemoryRouter><ProjectTeamsTab projectId="p-1" /></MemoryRouter>)
  }

  it('lists teams with access as gates, without a level', async () => {
    renderTab()
    const section = await screen.findByRole('region', { name: /팀 접근/ })
    await waitFor(() => expect(within(section).getByText('sre')).toBeDefined())
    expect(within(section).getByText('접근 허용')).toBeDefined()
    expect(within(section).queryByText('read')).toBeNull()
  })

  it('adds a team that does not have access yet', async () => {
    renderTab()
    await waitFor(() => expect(screen.getByText('sre')).toBeDefined())
    const select = screen.getByLabelText('팀 추가') as HTMLSelectElement
    // 이미 접근이 있는 팀은 고를 수 없다 (팀 목록과 접근 목록을 따로 불러오므로 둘 다 온 뒤를 기다린다)
    await waitFor(() =>
      expect(Array.from(select.options).map((o) => o.textContent)).toEqual(['팀 선택', 'auditors']),
    )
    fireEvent.change(select, { target: { value: 't-2' } })
    fireEvent.click(screen.getByRole('button', { name: '추가' }))
    await waitFor(() => expect(assignTeam).toHaveBeenCalledWith('p-1', 't-2', 'read'))
  })

  it('removes a team', async () => {
    renderTab()
    fireEvent.click(await screen.findByRole('button', { name: 'sre 접근 제거' }))
    await waitFor(() => expect(removeTeam).toHaveBeenCalledWith('p-1', 't-1'))
  })

  it('explains what each level allows', () => {
    renderTab()
    const matrix = screen.getByRole('region', { name: '권한 레벨이 허용하는 일' })
    const apply = within(matrix).getByRole('row', { name: /Apply 승인 · 실행/ })
    expect(apply.textContent).toBe('Apply 승인 · 실행—불가—불가✓가능✓가능')
  })
})
