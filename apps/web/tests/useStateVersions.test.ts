/**
 * Unit tests for useStateVersions hook
 * Requirements: 4.1, 4.3, 4.5, 4.7, 4.8
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, act } from '@testing-library/react'

/* ── mocks ─────────────────────────────────────────────── */

const mockListStateVersions = vi.fn()
const mockGetStateVersion = vi.fn()
const mockDownloadStateVersion = vi.fn()

vi.mock('@/services/workspace-api', () => ({
  workspaceApi: {
    listStateVersions: (...args: unknown[]) => mockListStateVersions(...args),
    getStateVersion: (...args: unknown[]) => mockGetStateVersion(...args),
    downloadStateVersion: (...args: unknown[]) => mockDownloadStateVersion(...args),
  },
}))

import { useStateVersions } from '../src/hooks/useStateVersions'

/* ── fixtures ──────────────────────────────────────────── */

const fakeVersions = [
  { id: 'sv-1', version_number: 1, serial: 1, run_id: 'run-1', created_at: '2024-01-01T00:00:00Z', workspace_id: 'ws-1' },
  { id: 'sv-3', version_number: 3, serial: 3, run_id: 'run-3', created_at: '2024-03-01T00:00:00Z', workspace_id: 'ws-1' },
  { id: 'sv-2', version_number: 2, serial: 2, run_id: 'run-2', created_at: '2024-02-01T00:00:00Z', workspace_id: 'ws-1' },
]

const fakeDetail = {
  id: 'sv-1',
  version_number: 1,
  serial: 1,
  run_id: 'run-1',
  created_at: '2024-01-01T00:00:00Z',
  workspace_id: 'ws-1',
  state: { resources: [] },
}

/* ── setup ──────────────────────────────────────────────── */

beforeEach(() => {
  vi.clearAllMocks()
})

/* ── tests ──────────────────────────────────────────────── */

describe('useStateVersions', () => {
  it('returns initial state', () => {
    const { result } = renderHook(() => useStateVersions())

    expect(result.current.versions).toEqual([])
    expect(result.current.selectedVersion).toBeNull()
    expect(result.current.loading).toBe(false)
    expect(result.current.error).toBeNull()
  })

  describe('fetchVersions', () => {
    it('fetches and sorts versions by created_at descending', async () => {
      mockListStateVersions.mockResolvedValue({ data: fakeVersions })

      const { result } = renderHook(() => useStateVersions())

      await act(async () => {
        await result.current.fetchVersions('ws-1')
      })

      expect(mockListStateVersions).toHaveBeenCalledWith('ws-1')
      expect(result.current.versions.map((v) => v.id)).toEqual(['sv-3', 'sv-2', 'sv-1'])
      expect(result.current.loading).toBe(false)
      expect(result.current.error).toBeNull()
    })

    it('sets error on failure', async () => {
      mockListStateVersions.mockRejectedValue({
        response: { data: { detail: '서버 오류' } },
      })

      const { result } = renderHook(() => useStateVersions())

      await act(async () => {
        await result.current.fetchVersions('ws-1')
      })

      expect(result.current.error).toBe('서버 오류')
      expect(result.current.versions).toEqual([])
    })

    it('uses fallback error message when detail is not available', async () => {
      mockListStateVersions.mockRejectedValue(new Error('Network error'))

      const { result } = renderHook(() => useStateVersions())

      await act(async () => {
        await result.current.fetchVersions('ws-1')
      })

      expect(result.current.error).toBe('State 버전 목록을 불러올 수 없습니다.')
    })

    it('manages loading state during fetch', async () => {
      let resolveList: (value: unknown) => void
      mockListStateVersions.mockReturnValue(
        new Promise((resolve) => { resolveList = resolve }),
      )

      const { result } = renderHook(() => useStateVersions())

      let promise: Promise<unknown>
      act(() => {
        promise = result.current.fetchVersions('ws-1')
      })

      expect(result.current.loading).toBe(true)

      await act(async () => {
        resolveList!({ data: [] })
        await promise!
      })

      expect(result.current.loading).toBe(false)
    })
  })

  describe('fetchVersionContent', () => {
    it('fetches version detail and sets selectedVersion', async () => {
      mockGetStateVersion.mockResolvedValue({ data: fakeDetail })

      const { result } = renderHook(() => useStateVersions())

      await act(async () => {
        await result.current.fetchVersionContent('ws-1', 'sv-1')
      })

      expect(mockGetStateVersion).toHaveBeenCalledWith('ws-1', 'sv-1')
      expect(result.current.selectedVersion).toEqual(fakeDetail)
    })

    it('sets error on failure', async () => {
      mockGetStateVersion.mockRejectedValue({
        response: { data: { detail: '버전을 찾을 수 없습니다.' } },
      })

      const { result } = renderHook(() => useStateVersions())

      await act(async () => {
        await result.current.fetchVersionContent('ws-1', 'sv-999')
      })

      expect(result.current.error).toBe('버전을 찾을 수 없습니다.')
    })

    it('treats 404 "State not found" as a missing state, not an error', async () => {
      // state-manager: S3 에 상태 파일이 없으면 404 {"detail": "State not found"}
      mockGetStateVersion.mockRejectedValue({ response: { status: 404, data: { detail: 'State not found' } } })

      const { result } = renderHook(() => useStateVersions())

      await act(async () => {
        await result.current.fetchVersionContent('ws-1', 'sv-1')
      })

      expect(result.current.error).toBeNull()
      expect(result.current.missing).toBe(true)
      expect(result.current.selectedVersion).toBeNull()
    })
  })

  describe('fetchVersions 404', () => {
    it('shows an empty list instead of an error', async () => {
      mockListStateVersions.mockRejectedValue({ response: { status: 404, data: { detail: 'State not found' } } })

      const { result } = renderHook(() => useStateVersions())

      await act(async () => {
        await result.current.fetchVersions('ws-1')
      })

      expect(result.current.error).toBeNull()
      expect(result.current.versions).toEqual([])
      expect(result.current.missing).toBe(true)
    })
  })

  describe('downloadState', () => {
    it('creates blob URL and triggers download', async () => {
      const fakeBlob = new Blob(['{}'], { type: 'application/json' })
      mockDownloadStateVersion.mockResolvedValue({ data: fakeBlob })

      const mockCreateObjectURL = vi.fn(() => 'blob:http://localhost/fake')
      const mockRevokeObjectURL = vi.fn()
      global.URL.createObjectURL = mockCreateObjectURL
      global.URL.revokeObjectURL = mockRevokeObjectURL

      const mockClick = vi.fn()
      const originalCreateElement = document.createElement.bind(document)
      const createElementSpy = vi.spyOn(document, 'createElement').mockImplementation((tag: string, options?: unknown) => {
        if (tag === 'a') {
          return { href: '', download: '', click: mockClick } as unknown
        }
        return originalCreateElement(tag, options)
      })
      const mockAppendChild = vi.spyOn(document.body, 'appendChild').mockImplementation((node) => node)
      const mockRemoveChild = vi.spyOn(document.body, 'removeChild').mockImplementation((node) => node)

      const { result } = renderHook(() => useStateVersions())

      await act(async () => {
        await result.current.downloadState('ws-1', 'sv-1')
      })

      expect(mockDownloadStateVersion).toHaveBeenCalledWith('ws-1', 'sv-1')
      expect(mockCreateObjectURL).toHaveBeenCalledWith(fakeBlob)
      expect(mockClick).toHaveBeenCalled()
      expect(mockRevokeObjectURL).toHaveBeenCalledWith('blob:http://localhost/fake')

      createElementSpy.mockRestore()
      mockAppendChild.mockRestore()
      mockRemoveChild.mockRestore()
    })

    it('sets error on download failure', async () => {
      mockDownloadStateVersion.mockRejectedValue({
        response: { data: { detail: '다운로드 실패' } },
      })

      const { result } = renderHook(() => useStateVersions())

      await act(async () => {
        await result.current.downloadState('ws-1', 'sv-1')
      })

      expect(result.current.error).toBe('다운로드 실패')
    })
  })

  describe('retry', () => {
    it('re-executes last failed fetchVersions call', async () => {
      mockListStateVersions.mockRejectedValueOnce(new Error('fail'))
      mockListStateVersions.mockResolvedValueOnce({ data: fakeVersions })

      const { result } = renderHook(() => useStateVersions())

      await act(async () => {
        await result.current.fetchVersions('ws-1')
      })

      expect(result.current.error).toBeTruthy()

      await act(async () => {
        result.current.retry()
      })

      // Wait for the retry to complete
      await act(async () => {
        await new Promise((r) => setTimeout(r, 0))
      })

      expect(mockListStateVersions).toHaveBeenCalledTimes(2)
      expect(result.current.versions.map((v) => v.id)).toEqual(['sv-3', 'sv-2', 'sv-1'])
      expect(result.current.error).toBeNull()
    })

    it('re-executes last failed fetchVersionContent call', async () => {
      mockGetStateVersion.mockRejectedValueOnce(new Error('fail'))
      mockGetStateVersion.mockResolvedValueOnce({ data: fakeDetail })

      const { result } = renderHook(() => useStateVersions())

      await act(async () => {
        await result.current.fetchVersionContent('ws-1', 'sv-1')
      })

      expect(result.current.error).toBeTruthy()

      await act(async () => {
        result.current.retry()
      })

      await act(async () => {
        await new Promise((r) => setTimeout(r, 0))
      })

      expect(mockGetStateVersion).toHaveBeenCalledTimes(2)
      expect(result.current.selectedVersion).toEqual(fakeDetail)
    })

    it('does nothing when no previous call exists', () => {
      const { result } = renderHook(() => useStateVersions())

      // Should not throw
      act(() => {
        result.current.retry()
      })

      expect(mockListStateVersions).not.toHaveBeenCalled()
      expect(mockGetStateVersion).not.toHaveBeenCalled()
    })
  })
})
