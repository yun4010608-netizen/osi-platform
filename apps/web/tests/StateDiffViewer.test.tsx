/**
 * Unit tests for StateDiffViewer
 * Requirements: 4.9 (두 버전의 JSON 내용을 diff 뷰어로 나란히 표시)
 */
import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import { StateDiffViewer } from '../src/components/workspace/StateDiffViewer'

describe('StateDiffViewer', () => {
  it('renders version labels as column headers', () => {
    render(
      <StateDiffViewer
        oldContent={{ a: 1 }}
        newContent={{ a: 2 }}
        oldVersionLabel="v1"
        newVersionLabel="v2"
      />,
    )

    expect(screen.getByText('v1')).toBeDefined()
    expect(screen.getByText('v2')).toBeDefined()
  })

  it('shows identical-content message when both objects are equal', () => {
    const content = { key: 'value', nested: { x: 1 } }

    render(
      <StateDiffViewer
        oldContent={content}
        newContent={content}
        oldVersionLabel="v1"
        newVersionLabel="v2"
      />,
    )

    expect(screen.getByText('두 버전의 내용이 동일합니다.')).toBeDefined()
  })

  it('renders diff lines when content differs', () => {
    render(
      <StateDiffViewer
        oldContent={{ name: 'alpha' }}
        newContent={{ name: 'beta' }}
        oldVersionLabel="v1"
        newVersionLabel="v2"
      />,
    )

    const viewer = screen.getByTestId('state-diff-viewer')
    // Should not show the "identical" message
    expect(screen.queryByText('두 버전의 내용이 동일합니다.')).toBeNull()
    // The diff viewer should contain text from both versions
    expect(viewer.textContent).toContain('alpha')
    expect(viewer.textContent).toContain('beta')
  })

  it('color-codes added lines with green background', () => {
    const { container } = render(
      <StateDiffViewer
        oldContent={{}}
        newContent={{ added: true }}
        oldVersionLabel="v1"
        newVersionLabel="v2"
      />,
    )

    // Added lines should have green background classes
    const greenLines = container.querySelectorAll('.bg-green-100')
    expect(greenLines.length).toBeGreaterThan(0)
  })

  it('color-codes removed lines with red background', () => {
    const { container } = render(
      <StateDiffViewer
        oldContent={{ removed: true }}
        newContent={{}}
        oldVersionLabel="v1"
        newVersionLabel="v2"
      />,
    )

    // Removed lines should have red background classes
    const redLines = container.querySelectorAll('.bg-red-100')
    expect(redLines.length).toBeGreaterThan(0)
  })

  it('converts JSON to pretty-printed strings for comparison', () => {
    const oldObj = { a: 1 }
    const newObj = { a: 1, b: 2 }

    render(
      <StateDiffViewer
        oldContent={oldObj}
        newContent={newObj}
        oldVersionLabel="Old"
        newVersionLabel="New"
      />,
    )

    const viewer = screen.getByTestId('state-diff-viewer')
    // Pretty-printed JSON uses indentation — the key "b" should appear
    expect(viewer.textContent).toContain('"b"')
  })
})
