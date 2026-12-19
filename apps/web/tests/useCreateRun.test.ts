/**
 * Unit tests for useCreateRun hook
 * Requirements: 1.3, 1.4, 1.5, 1.6
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, act } from '@testing-library/react'

/* ── mocks ─────────────────────────────────────────────── */

const mockNavigate = vi.fn()
const mockToast = vi.fn()
const mockCreate = vi.fn()

vi.mock('react-router-dom', () => ({
  useNavigate: () => mockNavigate,
}))

vi.mock('@/hooks/use-toast', () => ({
  useToast: () => ({ toast: mockToast }),
}))

vi.mock('@/services/run-api', () => ({
  runApi: {
    create: (...args: unknown[]) => mockCreate(...args),
  },
}))

import { useCreateRun } from '../src/hooks/useCreateRun'

/* ── fixtures ──────────────────────────────────────────── */

const fakeRun = {
  id: 'run-abc',
  workspace_id: 'ws-123',
  operation: 'plan' as const,
  status: 'pending',
  triggered_by: 'user',
  created_at: '2024-01-01T00:00:00Z',
}

/* ── setup ──────────────────────────────────────────────── */

beforeEach(() => {
  vi.clearAllMocks()
})

/* ── tests ──────────────────────────────────────────────── */

describe('useCreateRun', () => {
  it('returns createRun function and loading state', () => {
    const { result } = renderHook(() => useCreateRun())

    expect(typeof result.current.createRun).toBe('function')
    expect(result.current.loading).toBe(false)
  })

  it('calls runApi.create with workspace_id and operation', async () => {
    mockCreate.mockResolvedValue({ data: fakeRun })

    const { result } = renderHook(() => useCreateRun())

    await act(async () => {
      await result.current.createRun('ws-123', 'plan')
    })

    expect(mockCreate).toHaveBeenCalledWith({
      workspace_id: 'ws-123',
      operation: 'plan',
    })
  })

  it('shows success toast and navigates to /runs/:id on success', async () => {
    mockCreate.mockResolvedValue({ data: fakeRun })

    const { result } = renderHook(() => useCreateRun())

    await act(async () => {
      const run = await result.current.createRun('ws-123', 'plan')
      expect(run).toEqual(fakeRun)
    })

    expect(mockToast).toHaveBeenCalledWith({ title: 'Run이 생성되었습니다.' })
    expect(mockNavigate).toHaveBeenCalledWith('/workspaces/ws-123?tab=runs&run=run-abc')
  })

  it('shows error toast and returns null on failure', async () => {
    mockCreate.mockRejectedValue({
      response: { data: { detail: '권한이 없습니다.' } },
    })

    const { result } = renderHook(() => useCreateRun())

    await act(async () => {
      const run = await result.current.createRun('ws-123', 'apply')
      expect(run).toBeNull()
    })

    expect(mockToast).toHaveBeenCalledWith({
      variant: 'destructive',
      title: 'Run 생성 실패',
      description: '권한이 없습니다.',
    })
    expect(mockNavigate).not.toHaveBeenCalled()
  })

  it('manages loading state during API call', async () => {
    let resolveCreate: (value: unknown) => void
    mockCreate.mockReturnValue(
      new Promise((resolve) => { resolveCreate = resolve }),
    )

    const { result } = renderHook(() => useCreateRun())

    expect(result.current.loading).toBe(false)

    let promise: Promise<unknown>
    act(() => {
      promise = result.current.createRun('ws-123', 'plan')
    })

    expect(result.current.loading).toBe(true)

    await act(async () => {
      resolveCreate!({ data: fakeRun })
      await promise!
    })

    expect(result.current.loading).toBe(false)
  })

  it('uses fallback error message when detail is not available', async () => {
    mockCreate.mockRejectedValue(new Error('Network error'))

    const { result } = renderHook(() => useCreateRun())

    await act(async () => {
      const run = await result.current.createRun('ws-123', 'plan')
      expect(run).toBeNull()
    })

    expect(mockToast).toHaveBeenCalledWith({
      variant: 'destructive',
      title: 'Run 생성 실패',
      description: 'Run을 생성할 수 없습니다.',
    })
  })
})
