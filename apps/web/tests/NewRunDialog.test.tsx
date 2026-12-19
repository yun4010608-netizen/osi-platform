/**
 * Unit tests for NewRunDialog component
 * Requirements: 1.2, 1.4, 1.5, 1.6
 *
 * 1. 언제나 Plan 으로 시작한다 (Apply 를 고르는 칸이 없다 — 적용은 승인으로만)
 * 2. Confirm button is disabled during loading
 * 4. Success flow: createRun returns a run → onOpenChange(false) called
 * 5. Error flow: createRun returns null → onOpenChange NOT called with false
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'

/* ── mocks ─────────────────────────────────────────────── */

const mockCreateRun = vi.fn()
let mockLoading = false

vi.mock('@/hooks/useCreateRun', () => ({
  useCreateRun: () => ({
    createRun: mockCreateRun,
    loading: mockLoading,
  }),
}))

import { NewRunDialog } from '../src/components/workspace/NewRunDialog'

/* ── helpers ────────────────────────────────────────────── */

function renderDialog(overrides: Partial<{
  workspaceId: string
  workspaceName: string
  open: boolean
  onOpenChange: (open: boolean) => void
}> = {}) {
  const props = {
    workspaceId: 'ws-123',
    workspaceName: 'my-workspace',
    open: true,
    onOpenChange: vi.fn(),
    ...overrides,
  }
  const result = render(<NewRunDialog {...props} />)
  return { ...result, props }
}

/* ── setup ──────────────────────────────────────────────── */

beforeEach(() => {
  vi.clearAllMocks()
  mockLoading = false
})

/* ── tests ──────────────────────────────────────────────── */

describe('NewRunDialog - Plan 으로만 시작한다', () => {
  it('Apply 를 고르는 칸이 없다', () => {
    renderDialog()
    expect(screen.queryByRole('radio')).toBeNull()
    expect(screen.queryByText(/^Apply$/)).toBeNull()
  })

  it('shows dialog title with workspace name', () => {
    renderDialog({ workspaceName: 'test-ws' })
    expect(screen.getByText(/Plan 실행 — test-ws/)).toBeDefined()
  })

  it('Plan 을 만든다', async () => {
    mockCreateRun.mockResolvedValue({ id: 'run-1' })
    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'Plan 실행' }))
    await waitFor(() => expect(mockCreateRun).toHaveBeenCalledWith('ws-123', 'plan'))
  })
})

describe('NewRunDialog - loading state', () => {
  it('disables confirm button when loading is true', () => {
    mockLoading = true
    renderDialog()
    const confirmBtn = screen.getByRole('button', { name: /시작하는 중/ })
    expect(confirmBtn.hasAttribute('disabled')).toBe(true)
  })

  it('enables confirm button when loading is false', () => {
    renderDialog()
    expect(screen.getByRole('button', { name: 'Plan 실행' }).hasAttribute('disabled')).toBe(false)
  })
})

describe('NewRunDialog - result', () => {
  it('calls onOpenChange(false) when createRun returns a run', async () => {
    mockCreateRun.mockResolvedValue({ id: 'run-1' })
    const { props } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'Plan 실행' }))
    await waitFor(() => expect(props.onOpenChange).toHaveBeenCalledWith(false))
  })

  it('does NOT call onOpenChange(false) when createRun returns null', async () => {
    mockCreateRun.mockResolvedValue(null)
    const { props } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'Plan 실행' }))
    await waitFor(() => expect(mockCreateRun).toHaveBeenCalled())
    expect(props.onOpenChange).not.toHaveBeenCalledWith(false)
  })
})
