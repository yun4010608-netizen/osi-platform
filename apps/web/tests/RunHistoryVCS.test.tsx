/**
 * VCS Run 이력 표시 단위 테스트
 * Requirements: 11.1, 11.2, 11.3, 11.4, 11.5
 */
import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import type { Run } from '@/types'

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
    id: 'run-vcs-1',
    workspace_id: 'ws-1',
    operation: 'plan',
    status: 'completed',
    triggered_by: 'vcs',
    created_at: '2024-01-10T12:00:00Z',
    duration_seconds: 45,
    plan_summary: null,
    vcs_metadata: {
      commit_sha: 'abc1234567890def',
      commit_message: 'fix: update vpc cidr',
      sender_username: 'developer1',
    },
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

describe('RunHistoryRow - VCS 배지 (Req 11.1)', () => {
  it('triggered_by="vcs"이면 VCS 배지 표시', () => {
    renderRow(makeRun({ triggered_by: 'vcs' }))
    expect(screen.getByTestId('vcs-badge')).toBeDefined()
    expect(screen.getByTestId('vcs-badge').textContent).toBe('VCS')
  })

  it('triggered_by="ui"이면 VCS 배지 미표시', () => {
    renderRow(makeRun({ triggered_by: 'ui', vcs_metadata: null }))
    expect(screen.queryByTestId('vcs-badge')).toBeNull()
  })
})

describe('RunHistoryRow - Speculative 배지 (Req 11.5)', () => {
  it('is_speculative=true이면 Speculative 배지 표시', () => {
    renderRow(makeRun({ is_speculative: true }))
    expect(screen.getByTestId('speculative-badge')).toBeDefined()
    expect(screen.getByTestId('speculative-badge').textContent).toBe('Speculative')
  })

  it('is_speculative 미설정이면 Speculative 배지 미표시', () => {
    renderRow(makeRun({ is_speculative: undefined }))
    expect(screen.queryByTestId('speculative-badge')).toBeNull()
  })
})

describe('RunHistoryRow - 커밋 SHA (Req 11.2)', () => {
  it('확장 시 커밋 SHA 7자 축약 표시', () => {
    renderRow(makeRun())
    fireEvent.click(screen.getByTestId('run-row-run-vcs-1'))
    const sha = screen.getByTestId('commit-sha')
    expect(sha.textContent).toBe('abc1234')
  })
})

describe('RunHistoryRow - PR 번호 (Req 11.3)', () => {
  it('PR 번호가 있으면 확장 시 표시', () => {
    renderRow(makeRun({
      vcs_metadata: {
        commit_sha: 'abc1234567890def',
        commit_message: 'fix: update vpc cidr',
        sender_username: 'developer1',
        pr_number: 42,
        source_branch: 'feature/vpc',
        target_branch: 'main',
      },
    }))
    fireEvent.click(screen.getByTestId('run-row-run-vcs-1'))
    const pr = screen.getByTestId('pr-number')
    expect(pr.textContent).toBe('#42')
  })

  it('PR 번호가 없으면 PR 섹션 미표시', () => {
    renderRow(makeRun())
    fireEvent.click(screen.getByTestId('run-row-run-vcs-1'))
    expect(screen.queryByTestId('pr-number')).toBeNull()
  })
})

describe('RunHistoryRow - 커밋 메시지 (Req 11.4)', () => {
  it('VCS Run의 커밋 메시지를 설명으로 표시', () => {
    renderRow(makeRun())
    expect(screen.getByTestId('commit-message').textContent).toBe('fix: update vpc cidr')
  })

  it('vcs_metadata 없으면 triggered_by 표시', () => {
    renderRow(makeRun({ triggered_by: 'admin', vcs_metadata: null }))
    expect(screen.queryByTestId('commit-message')).toBeNull()
  })
})
