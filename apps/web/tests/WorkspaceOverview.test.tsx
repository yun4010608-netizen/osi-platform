/**
 * Unit tests for WorkspaceOverview
 * Requirements: 8.1–8.3 (개요 탭 최근 Run 요약 표시)
 *
 * 1. Run 이 없으면 "아직 실행된 Run이 없습니다" 메시지
 * 2. 최근 Run: 제목 · 작업 · 상태 배지 · 트리거 · 시간 · 5단계 레일
 * 3. 끝나지 않은 Run 은 "진행 중인 Run", 승인 대기면 "검토하고 승인"
 * 4. plan_summary 가 있으면 변경 칩 (+ ~ −)
 * 5. 실행 정책 · State · 접근 권한 · 정보 카드
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import type { Workspace, Run } from '@/types'

/* ── mocks ─────────────────────────────────────────────── */

vi.mock('@/lib/format', () => ({
  formatRelativeTime: (d: string) => `relative(${d})`,
}))

vi.mock('@/components/run/RunStatusBadge', () => ({
  RunStatusBadge: ({ status }: { status: string }) => (
    <span data-testid="run-status-badge">{status}</span>
  ),
}))

const runsState: { runs: Run[]; total: number } = { runs: [], total: 0 }
vi.mock('@/hooks/useWorkspacePermissions', () => ({
  useWorkspacePermissions: () => ({ actions: ['read', 'plan'], canManageVariables: false, loading: false }),
}))

vi.mock('@/hooks/useRuns', () => ({
  useRuns: () => ({ runs: runsState.runs, total: runsState.total, loading: false }),
}))

const getVCSTrigger = vi.fn()
const listStateVersions = vi.fn()
vi.mock('@/services/workspace-api', () => ({
  workspaceApi: {
    getVCSTrigger: (...args: unknown[]) => getVCSTrigger(...args),
    listStateVersions: (...args: unknown[]) => listStateVersions(...args),
  },
}))

const listResources = vi.fn()
vi.mock('@/services/state-api', () => ({
  stateApi: { listResources: (...args: unknown[]) => listResources(...args) },
}))

const listTeams = vi.fn()
const listEffectivePolicies = vi.fn()
vi.mock('@/services/project-api', () => ({
  projectApi: {
    listTeams: (...args: unknown[]) => listTeams(...args),
    listEffectivePolicies: (...args: unknown[]) => listEffectivePolicies(...args),
  },
}))

import { WorkspaceOverview } from '../src/components/workspace/WorkspaceOverview'

/* ── fixtures ──────────────────────────────────────────── */

const baseWorkspace: Workspace = {
  id: 'ws-1',
  name: 'test-workspace',
  description: 'A test workspace',
  project_id: 'prj-1',
  project_name: 'platform-core',
  vcs_repo_url: 'https://github.com/org/repo',
  vcs_branch: 'main',
  working_directory: 'infra/',
  opentofu_version: '1.11.5',
  auto_apply: false,
  plan_ai_summary_enabled: true,
  tags: [],
  last_run: null,
  created_at: '2024-01-01T00:00:00Z',
  updated_at: '2024-01-02T00:00:00Z',
}

const lastRun: Run = {
  id: 'run-1',
  workspace_id: 'ws-1',
  operation: 'plan',
  status: 'completed',
  triggered_by: 'ui',
  created_at: '2024-01-10T12:00:00Z',
  started_at: '2024-01-10T12:00:04Z',
  completed_at: '2024-01-10T12:02:16Z',
  duration_seconds: 132,
  plan_summary: null,
}

function renderOverview(workspace: Workspace = baseWorkspace) {
  return render(
    <MemoryRouter>
      <WorkspaceOverview workspace={workspace} />
    </MemoryRouter>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  runsState.runs = []
  runsState.total = 0
  getVCSTrigger.mockResolvedValue({
    data: {
      trigger_type: 'branch',
      trigger_enabled: true,
      file_trigger_enabled: true,
      file_trigger_patterns: ['stacks/eks/**'],
      pr_trigger_enabled: true,
      auto_apply_mode: 'disabled',
      include_submodules: false,
    },
  })
  listStateVersions.mockResolvedValue({
    data: {
      workspace_id: 'ws-1',
      total: 2,
      versions: [
        // 서버 StateVersion: version_number 는 없다
        { id: 'sv-1', workspace_id: 'ws-1', run_id: 'run-0', serial: 7, lineage: 'l', size_bytes: 10, md5_hash: 'x', created_at: '2024-01-03T00:00:00Z', created_by: null, s3_bucket: 'b', s3_key: 'k', s3_version_id: 'sv-1' },
        { id: 'sv-2', workspace_id: 'ws-1', run_id: 'run-1', serial: 8, lineage: 'l', size_bytes: 12, md5_hash: 'y', created_at: '2024-01-10T12:02:16Z', created_by: null, s3_bucket: 'b', s3_key: 'k', s3_version_id: 'sv-2' },
      ],
    },
  })
  listResources.mockResolvedValue({
    data: {
      workspace_id: 'ws-1',
      // 서버 ResourceListResponse: 관리 리소스만, attributes 포함
      resource_count: 2,
      total: 2,
      resources: [
        { address: 'aws_s3_bucket.a', type: 'aws_s3_bucket', name: 'a', provider: 'provider["registry.opentofu.org/hashicorp/aws"]', attributes: { bucket: 'a' } },
        { address: 'aws_iam_role.b', type: 'aws_iam_role', name: 'b', provider: 'provider["registry.opentofu.org/hashicorp/aws"]', attributes: { name: 'b' } },
      ],
    },
  })
  listTeams.mockResolvedValue({
    data: {
      total: 1,
      items: [{ id: 'ta-1', project_id: 'prj-1', team_id: 't-1', team_name: 'sre', access_level: 'write', created_at: '', updated_at: '' }],
    },
  })
  listEffectivePolicies.mockResolvedValue({
    data: {
      total: 3,
      policies: [
        { id: 'p1', enforcement_level: 'mandatory', enabled: true },
        { id: 'p2', enforcement_level: 'advisory', enabled: true },
        { id: 'p3', enforcement_level: 'mandatory', enabled: false },
      ],
    },
  })
})

/* ── tests ──────────────────────────────────────────────── */

describe('WorkspaceOverview - Run 없음 (Req 8.3)', () => {
  it('shows empty run message when there is no run', () => {
    renderOverview()
    expect(screen.getByText('아직 실행된 Run이 없습니다.')).toBeDefined()
  })
})

describe('WorkspaceOverview - 최근 Run (Req 8.1)', () => {
  it('shows title, operation, status badge, trigger, time and the stage rail', () => {
    renderOverview({ ...baseWorkspace, last_run: lastRun })

    const card = screen.getByRole('region', { name: '최근 Run' })
    expect(within(card).getByText('Plan', { selector: 'p' })).toBeDefined()
    expect(within(card).getByTestId('run-status-badge').textContent).toBe('completed')
    // 제목이 작업 이름(결과)이면 아랫줄에 작업 이름을 또 적지 않는다
    expect(card.textContent).toContain('run-1 · UI')
    expect(card.textContent).toContain('relative(2024-01-10T12:00:00Z)')

    const stages = within(card).getByRole('list', { name: 'Run 단계' })
    expect(within(stages).getAllByRole('listitem')).toHaveLength(5)
    // Plan 단계: started_at → completed_at = 2m 12s, 대기: 4s
    expect(stages.textContent).toContain('2m 12s')
    expect(stages.textContent).toContain('4s')
    expect(within(card).getByRole('link', { name: 'Run 보기' }).getAttribute('href')).toBe('/runs/run-1')
  })

  it('calls an unfinished run "진행 중인 Run" and asks for review when it needs approval', () => {
    runsState.runs = [{ ...lastRun, status: 'needs_confirmation', completed_at: null }]
    runsState.total = 1
    renderOverview()

    const card = screen.getByRole('region', { name: '진행 중인 Run' })
    expect(within(card).getByRole('link', { name: '검토하고 승인' })).toBeDefined()
    const current = card.querySelector('[aria-current="step"]')
    expect(current?.textContent).toContain('승인')
  })

  it('lists older runs under Run 기록 with a link to every run', () => {
    runsState.runs = [
      lastRun,
      { ...lastRun, id: 'run-0', operation: 'apply', triggered_by: 'vcs', vcs_metadata: { commit_sha: 'abc1234def', commit_message: 'feat: add bucket\n\nbody', sender_username: 'jlee' } },
    ]
    runsState.total = 12
    renderOverview()

    const history = screen.getByRole('region', { name: 'Run 기록' })
    expect(within(history).getByText('feat: add bucket')).toBeDefined()
    expect(within(history).getByText('run-0 · Apply')).toBeDefined()
    expect(within(history).getByText(/VCS · jlee/)).toBeDefined()
    expect(within(history).getByRole('link', { name: '전체 12개' }).getAttribute('href')).toBe('/workspaces/ws-1?tab=runs')
  })
})

describe('WorkspaceOverview - plan_summary 표시 (Req 8.2)', () => {
  it('shows additions, changes, and destructions chips', () => {
    renderOverview({
      ...baseWorkspace,
      last_run: { ...lastRun, plan_summary: { additions: 3, changes: 1, destructions: 2 } },
    })

    expect(screen.getByText('+3')).toBeDefined()
    expect(screen.getByText('~1')).toBeDefined()
    expect(screen.getByText('−2')).toBeDefined()
  })

  it('shows no chips when plan_summary is null', () => {
    renderOverview({ ...baseWorkspace, last_run: lastRun })
    expect(screen.queryByText('추가')).toBeNull()
  })
})

describe('WorkspaceOverview - 옆 카드', () => {
  it('shows run policy from the VCS trigger and effective policies', async () => {
    renderOverview()
    const card = screen.getByRole('region', { name: '실행 정책' })
    await waitFor(() => expect(card.textContent).toContain('Branch push'))
    expect(card.textContent).toContain('항상 승인')
    expect(card.textContent).toContain('stacks/eks/**')
    expect(within(card).getByRole('link', { name: '필수 1 · 권고 1' })).toBeDefined()
    expect(card.textContent).toContain('AI 요약켜짐')
  })

  it('says a workspace without VCS runs from the CLI and skips the trigger call', () => {
    renderOverview({ ...baseWorkspace, vcs_repo_url: '' })
    expect(screen.getByText('VCS 연결 없음 · CLI 로 실행')).toBeDefined()
    expect(getVCSTrigger).not.toHaveBeenCalled()
  })

  it('shows the latest state serial, last writer and resource counts', async () => {
    renderOverview()
    const card = screen.getByRole('region', { name: 'State' })
    await waitFor(() => expect(card.textContent).toContain('serial 8'))
    expect(card.textContent).toContain('run-1')
    expect(card.textContent).toContain('관리 리소스 2개')
  })

  it('shows team access inherited from the project', async () => {
    renderOverview()
    const card = screen.getByRole('region', { name: '접근 권한' })
    await waitFor(() => expect(within(card).getByText('sre')).toBeDefined())
    expect(within(card).getByText('접근 허용')).toBeDefined()
    expect(card.textContent).toContain('내 권한readplan')
    expect(within(card).getByRole('link', { name: 'platform-core에서 상속' })).toBeDefined()
  })

  it('says so when team access cannot be read', async () => {
    listTeams.mockRejectedValue(new Error('403'))
    renderOverview()
    await waitFor(() => expect(screen.getByText('팀 권한을 볼 수 없습니다.')).toBeDefined())
  })

  it('shows the workspace id and dates', () => {
    renderOverview()
    const card = screen.getByRole('region', { name: '정보' })
    expect(card.textContent).toContain('ws-1')
    expect(card.textContent).toContain('relative(2024-01-01T00:00:00Z)')
    expect(card.textContent).toContain('relative(2024-01-02T00:00:00Z)')
  })
})
