/**
 * 실행 런타임: 런타임 설정(바꾸기는 관리자), 실행 큐(보기 · 초기화는 operator 이상, 전체 취소는 관리자)
 * 모의 응답은 서버 응답 모양을 따른다:
 * - GET/PUT /v1/org/runtime-settings → OrgRuntimeSettingsResponse
 * - GET /v1/runs/queue/status → QueueStatusResponse
 * - DELETE /v1/runs/queue/active → {detail, removed_count}
 * - POST /v1/runs/queue/cancel-all → {detail, cancelled_count, cleaned_pods, purged_messages, reset_active}
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'

const mockToast = vi.fn()
vi.mock('@/hooks/use-toast', () => ({ useToast: () => ({ toast: mockToast }) }))
const auth = { role: 'administrator' }
vi.mock('@/contexts/OsiAuthContext', () => ({ useOsiAuth: () => ({ userRole: auth.role }) }))

const getRuntimeSettings = vi.fn()
const updateRuntimeSettings = vi.fn()
vi.mock('@/services/org-api', () => ({
  orgApi: {
    getRuntimeSettings: (...a: unknown[]) => getRuntimeSettings(...a),
    updateRuntimeSettings: (...a: unknown[]) => updateRuntimeSettings(...a),
  },
}))
const getQueueStatus = vi.fn()
const resetActiveRuns = vi.fn()
const cancelAllRuns = vi.fn()
vi.mock('@/services/run-api', () => ({
  runApi: {
    getQueueStatus: (...a: unknown[]) => getQueueStatus(...a),
    resetActiveRuns: (...a: unknown[]) => resetActiveRuns(...a),
    cancelAllRuns: (...a: unknown[]) => cancelAllRuns(...a),
  },
}))

import { RunsSettingsTab } from '../src/components/settings/RunsSettingsTab'

const settings = {
  max_concurrent_runs: 5,
  container_cpu_request: 1,
  container_cpu_limit: 2,
  container_memory_request_mb: 512,
  container_memory_limit_mb: 2048,
  execution_timeout_seconds: 7200,
}
const queue = {
  active_runs: ['run-a', 'run-b'],
  active_count: 2,
  total_queued: 1,
  max_concurrent: 5,
  workspace_queues: { 'ws-1': ['run-c'] },
  pending_workspaces: { 'ws-2': 'run-d' },
}

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'administrator'
  getRuntimeSettings.mockResolvedValue({ data: settings })
  getQueueStatus.mockResolvedValue({ data: queue })
})

describe('RunsSettingsTab', () => {
  it('saves runtime settings as an admin', async () => {
    updateRuntimeSettings.mockResolvedValue({ data: { ...settings, max_concurrent_runs: 8 } })
    render(<RunsSettingsTab />)
    const input = await screen.findByLabelText('최대 동시 실행 수')
    expect((input as HTMLInputElement).value).toBe('5')
    fireEvent.change(input, { target: { value: '8' } })
    fireEvent.click(screen.getByRole('button', { name: '런타임 설정 저장' }))
    await waitFor(() => expect(updateRuntimeSettings).toHaveBeenCalledWith({ ...settings, max_concurrent_runs: 8 }))
  })

  it('shows active and queued runs from the queue status', async () => {
    render(<RunsSettingsTab />)
    const section = await screen.findByRole('region', { name: '실행 큐' })
    await waitFor(() => expect(section.textContent).toContain('2 / 5 슬롯'))
    const rows = within(section).getAllByRole('row').slice(1)
    expect(rows.map((r) => r.textContent)).toEqual(['run-a실행 중—', 'run-b실행 중—', 'run-c큐에서 기다림ws-1'])
    expect(section.textContent).toContain('승인 대기 워크스페이스1')
  })

  it('confirms before resetting active runs', async () => {
    resetActiveRuns.mockResolvedValue({ data: { detail: 'Active runs reset', removed_count: 2 } })
    render(<RunsSettingsTab />)
    fireEvent.click(await screen.findByRole('button', { name: /실행 중 표시 초기화/ }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '초기화' }))
    await waitFor(() => expect(resetActiveRuns).toHaveBeenCalled())
    await waitFor(() => expect(mockToast).toHaveBeenCalledWith({ title: '실행 중 표시를 초기화했습니다 (2개)' }))
  })

  it('cancels all runs after confirming (admin)', async () => {
    cancelAllRuns.mockResolvedValue({
      data: { detail: '실행 중/대기 중 Run을 모두 취소했습니다.', cancelled_count: 3, cleaned_pods: 2, purged_messages: 1, reset_active: 2 },
    })
    render(<RunsSettingsTab />)
    fireEvent.click(await screen.findByRole('button', { name: /모든 Run 취소/ }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '모두 취소' }))
    await waitFor(() => expect(cancelAllRuns).toHaveBeenCalled())
    await waitFor(() =>
      expect(mockToast).toHaveBeenCalledWith({ title: '모든 Run 취소 완료', description: '취소 3건 · 파드 정리 2개 · 대기열 1건 비움' }),
    )
  })

  it('lets an operator see and reset the queue but not change settings or cancel all', async () => {
    auth.role = 'operator'
    render(<RunsSettingsTab />)
    expect(((await screen.findByLabelText('최대 동시 실행 수')) as HTMLInputElement).disabled).toBe(true)
    expect(screen.queryByRole('button', { name: '런타임 설정 저장' })).toBeNull()
    expect(await screen.findByRole('button', { name: /실행 중 표시 초기화/ })).toBeDefined()
    expect(screen.queryByRole('button', { name: /모든 Run 취소/ })).toBeNull()
  })

  it('does not ask a viewer’s browser for the queue', async () => {
    auth.role = 'viewer'
    render(<RunsSettingsTab />)
    expect(await screen.findByText('큐 상태는 operator 이상만 볼 수 있습니다.')).toBeDefined()
    expect(getQueueStatus).not.toHaveBeenCalled()
  })
})
