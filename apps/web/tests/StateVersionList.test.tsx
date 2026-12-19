/**
 * Unit tests for StateVersionList component
 * Requirements: 4.1, 4.2, 4.5, 4.8
 */
import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { StateVersionList } from '../src/components/workspace/StateVersionList'
import type { StateVersion } from '../src/types'

/* ── helpers ────────────────────────────────────────────── */

const defaultProps = {
  selectedVersionId: null as string | null,
  compareVersionId: null as string | null,
  onSelectVersion: vi.fn(),
  onToggleCompare: vi.fn(),
  onDownload: vi.fn(),
  loading: false,
}

const versions: StateVersion[] = [
  {
    id: 'sv-1',
    version_number: 3,
    serial: 10,
    run_id: 'run-abc12345',
    created_at: new Date(Date.now() - 3600_000).toISOString(),
    workspace_id: 'ws-1',
  },
  {
    id: 'sv-2',
    version_number: 2,
    serial: 9,
    run_id: 'run-def67890',
    created_at: new Date(Date.now() - 86400_000).toISOString(),
    workspace_id: 'ws-1',
  },
]

function renderList(overrides: Partial<typeof defaultProps> & { versions?: StateVersion[] } = {}) {
  const { versions: v = versions, ...rest } = overrides
  return render(
    <MemoryRouter>
      <StateVersionList {...defaultProps} versions={v} {...rest} />
    </MemoryRouter>,
  )
}

/* ── tests ──────────────────────────────────────────────── */

describe('StateVersionList - loading skeleton (Req 4.8)', () => {
  it('renders skeleton UI when loading', () => {
    renderList({ loading: true, versions: [] })
    expect(screen.getByTestId('state-version-skeleton')).toBeDefined()
  })

  it('does not render version rows when loading', () => {
    renderList({ loading: true })
    expect(screen.queryByTestId('state-version-sv-1')).toBeNull()
  })
})

describe('StateVersionList - empty state (Req 4.1)', () => {
  it('shows empty message when no versions', () => {
    renderList({ versions: [] })
    expect(screen.getByText('아직 Apply된 State가 없습니다.')).toBeDefined()
  })
})

describe('StateVersionList - version rows (Req 4.1, 4.2)', () => {
  it('renders version numbers', () => {
    renderList()
    expect(screen.getByText('v3')).toBeDefined()
    expect(screen.getByText('v2')).toBeDefined()
  })

  it('renders Terraform serial numbers', () => {
    renderList()
    expect(screen.getByText('serial 10')).toBeDefined()
    expect(screen.getByText('serial 9')).toBeDefined()
  })

  it('renders Run ID links pointing to /runs/:runId', () => {
    renderList()
    const link = screen.getByText('run-abc1').closest('a')
    expect(link).not.toBeNull()
    expect(link!.getAttribute('href')).toBe('/runs/run-abc12345')
  })

  it('renders relative time with absolute time tooltip', () => {
    renderList()
    // Find elements that have a title attribute (absolute time tooltip)
    const row = screen.getByTestId('state-version-sv-1')
    const timeSpan = row.querySelector('[title]')
    expect(timeSpan).not.toBeNull()
    expect(timeSpan!.textContent).toMatch(/전$/)
  })
})

describe('StateVersionList - selection highlight (Req 4.1)', () => {
  it('marks the selected version as current', () => {
    renderList({ selectedVersionId: 'sv-1' })
    const row = screen.getByTestId('state-version-sv-1')
    expect(row.getAttribute('aria-current')).toBe('true')
  })

  it('does not highlight unselected versions', () => {
    renderList({ selectedVersionId: 'sv-1' })
    const row = screen.getByTestId('state-version-sv-2')
    expect(row.getAttribute('aria-current')).toBeNull()
  })
})

describe('StateVersionList - click handlers (Req 4.1, 4.5)', () => {
  it('calls onSelectVersion when row is clicked', () => {
    const onSelectVersion = vi.fn()
    renderList({ onSelectVersion })
    fireEvent.click(screen.getByTestId('state-version-sv-1'))
    expect(onSelectVersion).toHaveBeenCalledWith('sv-1')
  })

  it('calls onDownload when download button is clicked', () => {
    const onDownload = vi.fn()
    renderList({ onDownload })
    const downloadBtn = screen.getByLabelText('v3 다운로드')
    fireEvent.click(downloadBtn)
    expect(onDownload).toHaveBeenCalledWith('sv-1')
  })

  it('calls onToggleCompare when checkbox is toggled', () => {
    const onToggleCompare = vi.fn()
    renderList({ onToggleCompare })
    const checkbox = screen.getByLabelText('v3 비교 선택')
    fireEvent.click(checkbox)
    expect(onToggleCompare).toHaveBeenCalledWith('sv-1')
  })
})

describe('StateVersionList - compare mode (Req 4.8)', () => {
  it('checks checkbox for selected version', () => {
    renderList({ selectedVersionId: 'sv-1' })
    const checkbox = screen.getByLabelText('v3 비교 선택') as HTMLInputElement
    expect(checkbox.checked).toBe(true)
  })

  it('checks checkbox for compare version', () => {
    renderList({ compareVersionId: 'sv-2' })
    const checkbox = screen.getByLabelText('v2 비교 선택') as HTMLInputElement
    expect(checkbox.checked).toBe(true)
  })
})
