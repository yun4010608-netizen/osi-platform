/**
 * Tests for SSE log streaming across plan → approval → apply phases
 * Validates: Requirement 10.6
 *
 * Verifies:
 * 1. LogStream re-initializes SSE when status changes to 'applying'
 * 2. Plan logs are preserved (REST fetch) after plan completes
 * 3. Apply logs stream via SSE during 'applying' status
 * 4. apply_output is displayed after completion
 * 5. Timeline sections open/close correctly per phase
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import type { Run } from '@/types'

/* ── track LogStream renders ─────────────────────────── */

const logStreamRenders: Array<{ runId: string; status: string }> = []

vi.mock('@/components/run/LogStream', () => ({
  LogStream: ({ runId, status }: { runId: string; status: string }) => {
    logStreamRenders.push({ runId, status })
    const isActive = status === 'running' || status === 'queued' || status === 'applying'
    return (
      <div data-testid={`log-stream-${status}`} data-run-id={runId}>
        {isActive ? `SSE streaming (${status})` : `REST logs (${status})`}
      </div>
    )
  },
  LogText: ({ text }: { text: string }) => <pre data-testid="log-text">{text}</pre>,
}))

vi.mock('@/components/run/ApprovalPanel', () => ({
  ApprovalPanel: ({ run }: { run: Run }) => (
    <div data-testid="approval-panel">Approval for {run.id}</div>
  ),
}))

vi.mock('@/components/run/RunStatusBadge', () => ({
  RunStatusBadge: ({ status }: { status: string }) => (
    <span data-testid="run-status-badge">{status}</span>
  ),
}))

vi.mock('@/components/run/ResourceChangeCard', () => ({
  ResourceChangeCard: () => <div data-testid="resource-change-card" />,
}))

vi.mock('@/lib/format', () => ({
  formatRelativeTime: (d: string) => `relative(${d})`,
}))

vi.mock('@/services/run-api', () => ({
  runApi: {
    get: vi.fn().mockResolvedValue({ data: null }),
    debugPlan: vi.fn().mockResolvedValue({ data: {} }),
    approvals: vi.fn().mockResolvedValue({ data: { approvals: [] } }),
    getLogs: vi.fn().mockResolvedValue({ data: { logs: '' } }),
    create: vi.fn().mockResolvedValue({ data: { id: 'run-new' } }),
  },
}))

vi.mock('@/contexts/OsiAuthContext', () => ({ useOsiAuth: () => ({ hasPermission: () => true }) }))

vi.mock('@/hooks/useRuns', () => ({
  useRun: vi.fn(),
}))

import { RunInlineDetail } from '../src/components/workspace/RunInlineDetail'
import { useRun } from '@/hooks/useRuns'

const mockUseRun = vi.mocked(useRun)

/* ── helpers ─────────────────────────────────────────── */

function makeRun(overrides: Partial<Run> = {}): Run {
  return {
    id: 'run-abc',
    workspace_id: 'ws-1',
    operation: 'plan',
    status: 'running',
    triggered_by: 'admin',
    created_at: '2024-01-10T12:00:00Z',
    started_at: '2024-01-10T12:00:01Z',
    completed_at: null,
    duration_seconds: null,
    plan_summary: null,
    apply_output: null,
    ...overrides,
  }
}

function renderDetail(run: Run) {
  mockUseRun.mockReturnValue({
    run,
    loading: false,
    error: null,
    refetch: vi.fn(),
  })
  return render(
    <MemoryRouter>
      <RunInlineDetail runId={run.id} onBack={vi.fn()} />
    </MemoryRouter>,
  )
}

/** 지금 단계 카드 (aria-current="step") */
function currentStage() {
  const stages = screen.getByRole('list', { name: 'Run 단계' })
  return stages.querySelector('[aria-current="step"]')
}

/* ── setup ───────────────────────────────────────────── */

beforeEach(() => {
  vi.clearAllMocks()
  logStreamRenders.length = 0
})

/* ── tests ───────────────────────────────────────────── */

describe('Phase 1: Plan streaming (status=running)', () => {
  it('renders LogStream with SSE streaming for plan phase', () => {
    renderDetail(makeRun({ status: 'running' }))

    const logStream = screen.getByTestId('log-stream-running')
    expect(logStream).toBeDefined()
    expect(logStream.textContent).toContain('SSE streaming (running)')
  })

  it('Plan log tab is selected during running and Apply tab is not available yet', () => {
    renderDetail(makeRun({ status: 'running' }))

    expect(screen.getByRole('tab', { name: 'Plan' }).getAttribute('aria-selected')).toBe('true')
    expect((screen.getByRole('tab', { name: 'Apply' }) as HTMLButtonElement).disabled).toBe(true)
    expect(screen.getByText(/SSE streaming \(running\)/)).toBeDefined()
  })
})

describe('Phase 2: Approval waiting (status=needs_confirmation)', () => {
  it('renders LogStream with REST fetch for plan logs', () => {
    renderDetail(makeRun({
      status: 'needs_confirmation',
      plan_summary: { additions: 2, changes: 1, destructions: 0 },
    }))

    const logStream = screen.getByTestId('log-stream-needs_confirmation')
    expect(logStream).toBeDefined()
    expect(logStream.textContent).toContain('REST logs (needs_confirmation)')
  })

  it('shows ApprovalPanel when status is needs_confirmation', () => {
    renderDetail(makeRun({ status: 'needs_confirmation' }))

    expect(screen.getByTestId('approval-panel')).toBeDefined()
  })

  it('plan logs are preserved via REST (not SSE)', () => {
    renderDetail(makeRun({ status: 'needs_confirmation' }))

    // The LogStream should receive a non-active status so it fetches via REST
    const planLogStream = logStreamRenders.find(r => r.status === 'needs_confirmation')
    expect(planLogStream).toBeDefined()
    expect(planLogStream!.runId).toBe('run-abc')
  })
})

describe('Phase 3: Apply streaming (status=applying)', () => {
  it('Plan section LogStream receives non-active status to preserve plan logs', () => {
    renderDetail(makeRun({
      status: 'applying',
      plan_summary: { additions: 2, changes: 1, destructions: 0 },
    }))

    // Plan section should pass a non-active status (needs_confirmation) to LogStream
    // so it fetches plan logs via REST instead of starting a new SSE stream
    const planLogStream = logStreamRenders.find(r => r.status === 'needs_confirmation')
    expect(planLogStream).toBeDefined()
  })

  it('Apply section renders LogStream with SSE streaming', () => {
    renderDetail(makeRun({
      status: 'applying',
      plan_summary: { additions: 2, changes: 1, destructions: 0 },
    }))

    const applyLogStream = screen.getByTestId('log-stream-applying')
    expect(applyLogStream).toBeDefined()
    expect(applyLogStream.textContent).toContain('SSE streaming (applying)')
  })

  it('Apply log tab is selected and the Apply stage is current during applying', () => {
    renderDetail(makeRun({
      status: 'applying',
      plan_summary: { additions: 2, changes: 1, destructions: 0 },
    }))

    expect(screen.getByRole('tab', { name: 'Apply' }).getAttribute('aria-selected')).toBe('true')
    expect(currentStage()?.textContent).toContain('Apply')
    expect(currentStage()?.textContent).toContain('적용 중')
  })
})

describe('Phase 4: Apply completed (status=completed with apply_output)', () => {
  it('displays apply_output in the Apply section', () => {
    renderDetail(makeRun({
      status: 'completed',
      plan_summary: { additions: 2, changes: 1, destructions: 0 },
      apply_output: 'Apply complete! Resources: 2 added, 1 changed, 0 destroyed.',
      completed_at: '2024-01-10T12:05:00Z',
    }))

    expect(screen.getByText(/Apply complete! Resources: 2 added/)).toBeDefined()
  })

  it('marks every stage done once apply has finished', () => {
    renderDetail(makeRun({
      status: 'completed',
      plan_summary: { additions: 2, changes: 1, destructions: 0 },
      apply_output: 'Apply complete!',
      completed_at: '2024-01-10T12:05:00Z',
    }))

    expect(currentStage()).toBeNull()
    const stages = screen.getByRole('list', { name: 'Run 단계' })
    expect(stages.textContent).not.toContain('(남음)')
    expect(screen.getByRole('tab', { name: 'Apply' }).getAttribute('aria-selected')).toBe('true')
  })

  it('Plan section still shows plan logs via REST after apply completes', () => {
    renderDetail(makeRun({
      status: 'completed',
      plan_summary: { additions: 2, changes: 1, destructions: 0 },
      apply_output: 'Apply complete!',
      completed_at: '2024-01-10T12:05:00Z',
    }))

    // Plan LogStream should receive 'completed' status (non-active → REST fetch)
    const planLogStream = logStreamRenders.find(r => r.status === 'completed')
    expect(planLogStream).toBeDefined()
  })
})

describe('Phase 4b: Apply failed (status=failed with apply_output)', () => {
  it('shows Apply failed section in timeline when apply fails', () => {
    renderDetail(makeRun({
      status: 'failed',
      plan_summary: { additions: 2, changes: 1, destructions: 0 },
      apply_output: 'Error: resource creation failed',
      completed_at: '2024-01-10T12:05:00Z',
    }))

    // 실패한 단계는 Apply (Plan 은 끝났다)
    expect(currentStage()?.textContent).toContain('Apply')
    expect(currentStage()?.textContent).toContain('실패')
    expect(screen.getByTestId('log-text').textContent).toContain('Error: resource creation failed')
  })
})

describe('실패한 Run', () => {
  it('Plan 에서 실패하면 실패 카드를 보이고 "인프라가 일치" 라고 말하지 않는다', async () => {
    renderDetail(makeRun({ status: 'failed', plan_summary: { additions: 0, changes: 0, destructions: 0 }, error_message: '' }))

    expect(screen.getByRole('heading', { name: 'Plan 단계에서 실패했습니다' })).toBeTruthy()
    expect(screen.getByText(/러너가 실패 이유를 남기지 않고 끝났습니다/)).toBeTruthy()
    expect(screen.queryByText(/인프라가 현재 구성과 일치합니다/)).toBeNull()
    expect(screen.getByRole('button', { name: '다시 Plan' })).toBeTruthy()
    // 가지 못한 단계는 실행 안 됨
    expect(screen.getAllByText('실행 안 됨').length).toBe(3)
  })

  it('러너가 남긴 실패 이유를 보여 준다', () => {
    renderDetail(makeRun({ status: 'failed', error_message: 'Error: no valid credential sources' }))
    expect(screen.getByText('Error: no valid credential sources')).toBeTruthy()
  })
})

describe('LogStream SSE re-initialization on status change', () => {
  it('Apply section LogStream appears with applying status after status transition', () => {
    // First render with 'running' status (plan phase)
    const runningRun = makeRun({ status: 'running' })
    mockUseRun.mockReturnValue({
      run: runningRun,
      loading: false,
      error: null,
      refetch: vi.fn(),
    })

    const { rerender } = render(
      <MemoryRouter>
        <RunInlineDetail runId="run-abc" onBack={vi.fn()} />
      </MemoryRouter>,
    )

    // During running, only plan LogStream exists with 'running' status
    expect(screen.getByTestId('log-stream-running')).toBeDefined()

    logStreamRenders.length = 0

    // Re-render with 'applying' status (after approval)
    mockUseRun.mockReturnValue({
      run: makeRun({ status: 'applying', plan_summary: { additions: 1, changes: 0, destructions: 0 } }),
      loading: false,
      error: null,
      refetch: vi.fn(),
    })

    rerender(
      <MemoryRouter>
        <RunInlineDetail runId="run-abc" onBack={vi.fn()} />
      </MemoryRouter>,
    )

    // After re-render, Apply section should have LogStream with 'applying' status
    const applyLogStream = screen.getByTestId('log-stream-applying')
    expect(applyLogStream).toBeDefined()
    expect(applyLogStream.textContent).toContain('SSE streaming (applying)')

    // Plan section should have LogStream with non-active status (needs_confirmation)
    const planLogStream = screen.getByTestId('log-stream-needs_confirmation')
    expect(planLogStream).toBeDefined()
    expect(planLogStream.textContent).toContain('REST logs (needs_confirmation)')
  })
})

describe('Timeline section visibility per phase', () => {
  it('shows Plan as the current stage and no Apply log during running', () => {
    renderDetail(makeRun({ status: 'running' }))

    expect(currentStage()?.textContent).toContain('Plan')
    expect(currentStage()?.textContent).toContain('진행 중')
    expect(screen.queryByTestId('log-stream-applying')).toBeNull()
  })

  it('treats a running run with plan output as applying after approval', () => {
    renderDetail(makeRun({ status: 'running', plan_output: 'Plan: 1 to add', plan_summary: { additions: 1, changes: 0, destructions: 0 } }))

    expect(currentStage()?.textContent).toContain('Apply')
    expect(screen.getByTestId('log-stream-applying')).toBeDefined()
    expect(screen.getByTestId('log-text').textContent).toBe('Plan: 1 to add')
  })

  it('shows the approval stage and panel during needs_confirmation', () => {
    renderDetail(makeRun({ status: 'needs_confirmation' }))

    expect(currentStage()?.textContent).toContain('승인')
    expect(screen.getByTestId('approval-panel')).toBeDefined()
  })

  it('shows Plan done and Apply current during applying', () => {
    renderDetail(makeRun({
      status: 'applying',
      plan_summary: { additions: 1, changes: 0, destructions: 0 },
    }))

    const stages = screen.getByRole('list', { name: 'Run 단계' })
    const plan = within(stages).getAllByRole('listitem')[1]
    expect(plan.textContent).toContain('(끝남)')
    expect(plan.textContent).toContain('리소스 1개 변경')
    expect(currentStage()?.textContent).toContain('적용 중')
  })

  it('offers cancel only while the run can be cancelled', () => {
    renderDetail(makeRun({ status: 'running' }))
    expect(screen.getByRole('button', { name: 'Run 취소' })).toBeDefined()
  })

  it('does not offer cancel for a finished run', () => {
    renderDetail(makeRun({ status: 'completed', completed_at: '2024-01-10T12:05:00Z' }))
    expect(screen.queryByRole('button', { name: 'Run 취소' })).toBeNull()
  })
})
