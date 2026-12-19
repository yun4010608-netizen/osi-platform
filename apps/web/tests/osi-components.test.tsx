/**
 * 디자인 시스템 공통 부품: 상태 배지 · 레일 · 변경 수 · 변경 칩 · 밑줄 탭 · 필터 칩 · 단계 목록
 */
import { describe, it, expect, vi } from 'vitest'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { RunStatusBadge } from '../src/components/run/RunStatusBadge'
import { RunRail } from '../src/components/osi/RunRail'
import { ChangeChip, ChangeCounts } from '../src/components/osi/ChangeCounts'
import { SectionTabs } from '../src/components/osi/SectionTabs'
import { FilterChip } from '../src/components/osi/FilterChip'
import { RunStageList } from '../src/components/osi/RunStageList'
import { StatCard } from '../src/components/osi/StatCard'

describe('RunStatusBadge', () => {
  it('shows the Korean status name with a dot', () => {
    const { container } = render(<RunStatusBadge status="needs_confirmation" />)
    expect(screen.getByText('승인 대기')).toBeDefined()
    expect(container.querySelector('[aria-hidden="true"]')).not.toBeNull()
  })

  it('falls back to the raw status for unknown values', () => {
    // @ts-expect-error 서버가 모르는 상태를 보낼 때
    render(<RunStatusBadge status="weird" />)
    expect(screen.getByText('weird')).toBeDefined()
  })
})

describe('RunRail', () => {
  it('draws five decorative segments marked by state', () => {
    render(<RunRail status="needs_confirmation" operation="plan" />)
    const rail = screen.getByTestId('run-rail')
    expect(rail.getAttribute('aria-hidden')).toBe('true')
    const states = Array.from(rail.children).map((el) => el.getAttribute('data-state'))
    expect(states).toEqual(['done', 'done', 'done', 'current', 'pending'])
  })

  it('moves to Apply when the run is in its apply phase', () => {
    render(<RunRail status="running" operation="plan" applyPhase />)
    const states = Array.from(screen.getByTestId('run-rail').children).map((el) => el.getAttribute('data-state'))
    expect(states[4]).toBe('current')
  })
})

describe('ChangeCounts', () => {
  it('shows + ~ − with an accessible summary', () => {
    render(<ChangeCounts add={2} change={1} destroy={0} />)
    const counts = screen.getByLabelText('추가 2, 변경 1, 삭제 0')
    expect(counts.textContent).toBe('+2~1−0')
  })

  it('says 변경 없음 when everything is zero and — when unknown', () => {
    const { rerender } = render(<ChangeCounts add={0} change={0} destroy={0} />)
    expect(screen.getByText('변경 없음')).toBeDefined()
    rerender(<ChangeCounts />)
    expect(screen.getByText('—')).toBeDefined()
  })
})

describe('ChangeChip', () => {
  it('uses the CLI sign and a Korean label', () => {
    render(<ChangeChip kind="replace" count={1} />)
    expect(screen.getByText('±1')).toBeDefined()
    expect(screen.getByText('교체')).toBeDefined()
  })
})

describe('SectionTabs', () => {
  it('renders links and marks the current tab', () => {
    render(
      <MemoryRouter>
        <SectionTabs
          label="워크스페이스 탭"
          current="runs"
          tabs={[
            { key: 'overview', label: '개요', to: '/workspaces/ws-1?tab=overview' },
            { key: 'runs', label: 'Runs', to: '/workspaces/ws-1?tab=runs' },
          ]}
        />
      </MemoryRouter>,
    )
    const nav = screen.getByRole('navigation', { name: '워크스페이스 탭' })
    const runs = within(nav).getByRole('link', { name: 'Runs' })
    expect(runs.getAttribute('aria-current')).toBe('page')
    expect(runs.getAttribute('href')).toBe('/workspaces/ws-1?tab=runs')
    expect(within(nav).getByRole('link', { name: '개요' }).getAttribute('aria-current')).toBeNull()
  })
})

describe('FilterChip', () => {
  it('is a toggle button with a count', () => {
    const onClick = vi.fn()
    render(<FilterChip pressed={false} onClick={onClick} count={3}>실패</FilterChip>)
    const chip = screen.getByRole('button', { name: /실패/ })
    expect(chip.getAttribute('aria-pressed')).toBe('false')
    expect(chip.textContent).toContain('3')
    fireEvent.click(chip)
    expect(onClick).toHaveBeenCalled()
  })
})

describe('RunStageList', () => {
  it('lists five stages and marks the current one', () => {
    render(
      <RunStageList
        run={{ status: 'policy_blocked', operation: 'plan', created_at: '2024-01-10T12:00:00Z', policy_status: 'blocked' }}
      />,
    )
    const list = screen.getByRole('list', { name: 'Run 단계' })
    const items = within(list).getAllByRole('listitem')
    expect(items).toHaveLength(5)
    expect(items[2].getAttribute('aria-current')).toBe('step')
    expect(items[2].textContent).toContain('차단')
  })
})

describe('StatCard', () => {
  it('shows label, value and hint', () => {
    render(<StatCard label="승인 대기" value={2} hint="가장 오래된 요청 3분 전" tone="warning" />)
    expect(screen.getByText('승인 대기')).toBeDefined()
    expect(screen.getByText('2')).toBeDefined()
    expect(screen.getByText('가장 오래된 요청 3분 전')).toBeDefined()
  })
})
