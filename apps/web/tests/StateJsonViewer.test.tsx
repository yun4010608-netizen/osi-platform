/**
 * Unit tests for StateJsonViewer component
 * Requirements: 4.3, 4.4, 4.8
 */
import { describe, it, expect } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { StateJsonViewer } from '../src/components/workspace/StateJsonViewer'

/* ── helpers ────────────────────────────────────────────── */

const sampleContent: Record<string, unknown> = {
  version: 4,
  terraform_version: '1.5.0',
  resources: [
    { type: 'aws_instance', name: 'web', provider: 'aws' },
  ],
  outputs: {
    ip: { value: '10.0.0.1', type: 'string' },
  },
}

/* ── tests ──────────────────────────────────────────────── */

describe('StateJsonViewer - loading skeleton (Req 4.8)', () => {
  it('renders skeleton UI when loading', () => {
    render(<StateJsonViewer content={null} loading={true} versionLabel="v3" />)
    expect(screen.getByTestId('state-json-skeleton')).toBeDefined()
  })

  it('does not render JSON tree when loading', () => {
    render(<StateJsonViewer content={sampleContent} loading={true} versionLabel="v3" />)
    expect(screen.queryByTestId('state-json-tree')).toBeNull()
  })
})

describe('StateJsonViewer - empty state (Req 4.3)', () => {
  it('shows "버전을 선택하세요" when content is null', () => {
    render(<StateJsonViewer content={null} loading={false} versionLabel="" />)
    expect(screen.getByText('버전을 선택하세요')).toBeDefined()
  })
})

describe('StateJsonViewer - JSON rendering (Req 4.3, 4.4)', () => {
  it('renders version label as header', () => {
    render(<StateJsonViewer content={sampleContent} loading={false} versionLabel="v3 – State" />)
    expect(screen.getByText('v3 – State')).toBeDefined()
  })

  it('renders JSON tree container', () => {
    render(<StateJsonViewer content={sampleContent} loading={false} versionLabel="v3" />)
    expect(screen.getByTestId('state-json-tree')).toBeDefined()
  })

  it('renders top-level keys from content', () => {
    render(<StateJsonViewer content={sampleContent} loading={false} versionLabel="v3" />)
    const tree = screen.getByTestId('state-json-tree')
    expect(tree.textContent).toContain('"version"')
    expect(tree.textContent).toContain('"terraform_version"')
    expect(tree.textContent).toContain('"resources"')
    expect(tree.textContent).toContain('"outputs"')
  })

  it('renders primitive values with syntax highlighting', () => {
    render(<StateJsonViewer content={sampleContent} loading={false} versionLabel="v3" />)
    const tree = screen.getByTestId('state-json-tree')
    // number value
    expect(tree.textContent).toContain('4')
    // string value
    expect(tree.textContent).toContain('"1.5.0"')
  })
})

describe('StateJsonViewer - search (Req 4.4)', () => {
  it('renders search input', () => {
    render(<StateJsonViewer content={sampleContent} loading={false} versionLabel="v3" />)
    expect(screen.getByLabelText('JSON 검색')).toBeDefined()
  })

  it('filters JSON tree based on search term', () => {
    render(<StateJsonViewer content={sampleContent} loading={false} versionLabel="v3" />)
    const searchInput = screen.getByLabelText('JSON 검색')
    fireEvent.change(searchInput, { target: { value: 'terraform_version' } })
    const tree = screen.getByTestId('state-json-tree')
    expect(tree.textContent).toContain('"terraform_version"')
  })
})

describe('StateJsonViewer - collapse/expand (Req 4.4)', () => {
  it('shows top-level keys expanded by default (depth 0 < defaultExpandDepth 1)', () => {
    render(<StateJsonViewer content={sampleContent} loading={false} versionLabel="v3" />)
    const tree = screen.getByTestId('state-json-tree')
    // Top-level keys should be visible since root is expanded
    expect(tree.textContent).toContain('"version"')
    expect(tree.textContent).toContain('"terraform_version"')
  })

  it('expands all nested objects by default', () => {
    render(<StateJsonViewer content={sampleContent} loading={false} versionLabel="v3" />)
    const tree = screen.getByTestId('state-json-tree')
    // All levels should be expanded — nested "value" inside outputs.ip should be visible
    expect(tree.textContent).toContain('"outputs"')
    expect(tree.textContent).toContain('"value"')
    expect(tree.textContent).toContain('"10.0.0.1"')
  })
})

describe('StateJsonViewer - read-only (Req 4.4)', () => {
  it('renders with select-text class for read-only viewing', () => {
    render(<StateJsonViewer content={sampleContent} loading={false} versionLabel="v3" />)
    const tree = screen.getByTestId('state-json-tree')
    expect(tree.className).toContain('select-text')
  })
})
