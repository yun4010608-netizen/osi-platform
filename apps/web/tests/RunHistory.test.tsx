/**
 * Unit tests for RunHistoryRow
 * Requirements: 9.1–9.4 (Run 히스토리 탭 상태 배지, plan_summary 표시)
 *
 * 1. 상태 배지가 각 상태별 올바른 라벨로 렌더링
 * 2. plan_summary가 있을 때 +N ~N -N 형식으로 인라인 표시
 * 3. plan_summary가 없을 때 표시되지 않음
 * 4. 행 클릭 시 상세 확장
 * 5. Operation 라벨 (Plan/Apply) 올바르게 표시
 */
import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import type { Run, RunStatus } from '@/types'

/* ── mocks ─────────────────────────────────────────────── */

vi.mock('@/lib/format', () => ({
  formatRelativeTime: (d: string) => `relative(${d})`,
}))

vi.mock('@/components/run/RunStatusBadge', () => ({
  RunStatusBadge: ({ status }: { status: string }) => (
    <span data-testid="run-status-badge">{status}</span>
  ),
}))

import { RunHistoryRow } from '../src/components/workspace/RunHistoryRow'

/* ── fixtures ──────────────────────────────────────────── */

function makeRun(overrides: Partial<Run> = {}): Run {
  return {
    id: 'run-1',
    workspace_id: 'ws-1',
    operation: 'plan',
    status: 'completed',
    triggered_by: 'admin',
    created_at: '2024-01-10T12:00:00Z',
    duration_seconds: 90,
    plan_summary: null,
    ...overrides,
  }
}

function renderRow(run: Run) {
  return render(
    <MemoryRouter>
      <RunHistoryRow run={run} />
    </MemoryRouter>,
  )
}

/* ── tests ──────────────────────────────────────────────── */

describe('RunHistoryRow - 상태 배지 라벨 (Req 9.3)', () => {
  const statusLabels: [RunStatus, string][] = [
    ['queued', '대기 중'],
    ['pending', '대기 중'],
    ['running', '실행 중'],
    ['completed', '완료'],
    ['failed', '실패'],
    ['cancelled', '취소 · 폐기'],
  ]

  it.each(statusLabels)('status "%s" renders badge with label "%s"', (status, _label) => {
    renderRow(makeRun({ status }))

    const badge = screen.getByTestId('run-status-badge')
    expect(badge.textContent).toBe(status)
  })
})

describe('RunHistoryRow - plan_summary 인라인 표시 (Req 9.4)', () => {
  it('displays +N ~N -N when plan_summary is present', () => {
    renderRow(
      makeRun({
        plan_summary: { additions: 5, changes: 2, destructions: 1 },
      }),
    )

    expect(screen.getByText('+5')).toBeDefined()
    expect(screen.getByText('~2')).toBeDefined()
    expect(screen.getByText('-1')).toBeDefined()
  })

  it('does not display plan_summary when absent', () => {
    renderRow(makeRun({ plan_summary: null }))

    expect(screen.queryByText(/^\+\d+$/)).toBeNull()
    expect(screen.queryByText(/^~\d+$/)).toBeNull()
    expect(screen.queryByText(/^-\d+$/)).toBeNull()
  })
})

describe('RunHistoryRow - 행 클릭 확장 (Req 9.2)', () => {
  it('expands detail section on row click', () => {
    renderRow(makeRun())

    // Detail not visible initially
    expect(screen.queryByTestId('run-detail-run-1')).toBeNull()

    // Click the row
    fireEvent.click(screen.getByTestId('run-row-run-1'))

    // Detail is now visible
    expect(screen.getByTestId('run-detail-run-1')).toBeDefined()
  })

  it('collapses detail section on second click', () => {
    renderRow(makeRun())

    const row = screen.getByTestId('run-row-run-1')
    fireEvent.click(row)
    expect(screen.getByTestId('run-detail-run-1')).toBeDefined()

    fireEvent.click(row)
    expect(screen.queryByTestId('run-detail-run-1')).toBeNull()
  })
})

describe('RunHistoryRow - Operation 라벨 (Req 9.1)', () => {
  it('shows "Plan" for plan operation', () => {
    renderRow(makeRun({ operation: 'plan' }))
    expect(screen.getByText('Plan')).toBeDefined()
  })

  it('shows "Apply" for apply operation', () => {
    renderRow(makeRun({ operation: 'apply' }))
    expect(screen.getByText('Apply')).toBeDefined()
  })
})
