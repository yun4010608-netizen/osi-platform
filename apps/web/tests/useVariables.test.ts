/**
 * Unit tests for useVariables hook
 * Requirements: 요구사항 7 - 변수 탭 프론트엔드 API 연동
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, waitFor, act } from '@testing-library/react'
import type { Variable, VariableCreate, VariableUpdate } from '@/types'

/* ── mocks ─────────────────────────────────────────────── */

const mockListVariables = vi.fn()
const mockCreateVariable = vi.fn()
const mockUpdateVariable = vi.fn()
const mockDeleteVariable = vi.fn()

vi.mock('@/services/workspace-api', () => ({
  workspaceApi: {
    listVariables: (...args: unknown[]) => mockListVariables(...args),
    createVariable: (...args: unknown[]) => mockCreateVariable(...args),
    updateVariable: (...args: unknown[]) => mockUpdateVariable(...args),
    deleteVariable: (...args: unknown[]) => mockDeleteVariable(...args),
  },
}))

import { useVariables } from '../src/hooks/useVariables'

/* ── fixtures ──────────────────────────────────────────── */

const fakeVariable: Variable = {
  id: 'var-1',
  key: 'AWS_REGION',
  value: 'ap-northeast-2',
  description: 'AWS region',
  category: 'env',
  sensitive: false,
  hcl: false,
}

const fakeVariable2: Variable = {
  id: 'var-2',
  key: 'TF_VAR_name',
  value: 'test',
  category: 'terraform',
  sensitive: false,
  hcl: false,
}

const WORKSPACE_ID = 'ws-123'

/* ── helpers ────────────────────────────────────────────── */

beforeEach(() => {
  vi.clearAllMocks()
})

/* ── tests ──────────────────────────────────────────────── */

describe('useVariables', () => {
  it('fetches variables on mount', async () => {
    mockListVariables.mockResolvedValue({ data: { items: [fakeVariable], total: 1 } })

    const { result } = renderHook(() => useVariables(WORKSPACE_ID))

    expect(result.current.loading).toBe(true)

    await waitFor(() => expect(result.current.loading).toBe(false))

    expect(mockListVariables).toHaveBeenCalledWith(WORKSPACE_ID)
    expect(result.current.variables).toEqual([fakeVariable])
    expect(result.current.error).toBeNull()
  })

  it('sets error when fetch fails', async () => {
    mockListVariables.mockRejectedValue({
      response: { data: { detail: '권한이 없습니다.' } },
    })

    const { result } = renderHook(() => useVariables(WORKSPACE_ID))

    await waitFor(() => expect(result.current.loading).toBe(false))

    expect(result.current.error).toBe('권한이 없습니다.')
    expect(result.current.variables).toEqual([])
  })

  it('creates a variable and refreshes the list', async () => {
    const newVar: Variable = { ...fakeVariable2 }
    mockCreateVariable.mockResolvedValue({ data: newVar })
    mockListVariables
      .mockResolvedValueOnce({ data: { items: [fakeVariable], total: 1 } })
      .mockResolvedValueOnce({ data: { items: [fakeVariable, newVar], total: 2 } })

    const { result } = renderHook(() => useVariables(WORKSPACE_ID))
    await waitFor(() => expect(result.current.loading).toBe(false))

    const createData: VariableCreate = { key: 'TF_VAR_name', value: 'test', category: 'terraform' }

    await act(async () => {
      await result.current.createVariable(createData)
    })

    expect(mockCreateVariable).toHaveBeenCalledWith(WORKSPACE_ID, createData)
    expect(result.current.saving).toBe(false)
    expect(result.current.variables).toEqual([fakeVariable, newVar])
  })

  it('updates a variable and refreshes the list', async () => {
    const updated: Variable = { ...fakeVariable, value: 'us-east-1' }
    mockUpdateVariable.mockResolvedValue({ data: updated })
    mockListVariables
      .mockResolvedValueOnce({ data: { items: [fakeVariable], total: 1 } })
      .mockResolvedValueOnce({ data: { items: [updated], total: 1 } })

    const { result } = renderHook(() => useVariables(WORKSPACE_ID))
    await waitFor(() => expect(result.current.loading).toBe(false))

    const updateData: VariableUpdate = { value: 'us-east-1' }

    await act(async () => {
      await result.current.updateVariable('var-1', updateData)
    })

    expect(mockUpdateVariable).toHaveBeenCalledWith(WORKSPACE_ID, 'var-1', updateData)
    expect(result.current.saving).toBe(false)
    expect(result.current.variables).toEqual([updated])
  })

  it('deletes a variable and refreshes the list', async () => {
    mockDeleteVariable.mockResolvedValue({})
    mockListVariables
      .mockResolvedValueOnce({ data: { items: [fakeVariable, fakeVariable2], total: 2 } })
      .mockResolvedValueOnce({ data: { items: [fakeVariable2], total: 1 } })

    const { result } = renderHook(() => useVariables(WORKSPACE_ID))
    await waitFor(() => expect(result.current.loading).toBe(false))

    await act(async () => {
      await result.current.deleteVariable('var-1')
    })

    expect(mockDeleteVariable).toHaveBeenCalledWith(WORKSPACE_ID, 'var-1')
    expect(result.current.deleting).toBe(false)
    expect(result.current.variables).toEqual([fakeVariable2])
  })

  it('sets error when create fails', async () => {
    mockListVariables.mockResolvedValue({ data: { items: [fakeVariable], total: 1 } })
    mockCreateVariable.mockRejectedValue({
      response: { data: { detail: '키가 중복됩니다.' } },
    })

    const { result } = renderHook(() => useVariables(WORKSPACE_ID))
    await waitFor(() => expect(result.current.loading).toBe(false))

    await act(async () => {
      try {
        await result.current.createVariable({ key: 'AWS_REGION', category: 'env' })
      } catch { /* expected */ }
    })

    expect(result.current.error).toBe('키가 중복됩니다.')
    expect(result.current.saving).toBe(false)
  })

  it('sets error when delete fails', async () => {
    mockListVariables.mockResolvedValue({ data: { items: [fakeVariable], total: 1 } })
    mockDeleteVariable.mockRejectedValue({
      response: { data: { detail: '삭제 권한이 없습니다.' } },
    })

    const { result } = renderHook(() => useVariables(WORKSPACE_ID))
    await waitFor(() => expect(result.current.loading).toBe(false))

    await act(async () => {
      try {
        await result.current.deleteVariable('var-1')
      } catch { /* expected */ }
    })

    expect(result.current.error).toBe('삭제 권한이 없습니다.')
    expect(result.current.deleting).toBe(false)
  })

  it('handles array response format (no items wrapper)', async () => {
    mockListVariables.mockResolvedValue({ data: [fakeVariable, fakeVariable2] })

    const { result } = renderHook(() => useVariables(WORKSPACE_ID))
    await waitFor(() => expect(result.current.loading).toBe(false))

    expect(result.current.variables).toEqual([fakeVariable, fakeVariable2])
  })
})
