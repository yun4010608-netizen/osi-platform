import { useCallback, useEffect, useRef, useState } from 'react'
import { runApi } from '@/services/run-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type { Run } from '@/types'

const DEFAULT_PAGE_SIZE = 20

export function useRuns(workspaceId?: string, page: number = 1, pageSize: number = DEFAULT_PAGE_SIZE) {
  const [runs, setRuns] = useState<Run[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const initialized = useRef(false)

  const fetch = useCallback(async () => {
    if (!initialized.current) setLoading(true)
    try {
      const params: Record<string, string | number> = {
        limit: pageSize,
        offset: (page - 1) * pageSize,
      }
      if (workspaceId) params.workspace_id = workspaceId
      const { data } = await runApi.list(params)
      const list = data.runs ?? (Array.isArray(data) ? data : [])
      setRuns(list)
      setTotal(data.total ?? list.length)
      setError(null)
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, 'Run 목록을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
      initialized.current = true
    }
  }, [workspaceId, page, pageSize])

  useEffect(() => {
    initialized.current = false
    fetch()
  }, [fetch])

  // 활성 상태 Run이 있으면 폴링, 없어도 30초마다 갱신
  useEffect(() => {
    const hasRunning = runs.some(r => r.status === 'running' || r.status === 'applying')
    const hasWaiting = runs.some(r => r.status === 'queued' || r.status === 'pending' || r.status === 'needs_confirmation')
    const interval = setInterval(fetch, hasRunning ? 5000 : hasWaiting ? 15000 : 30000)
    return () => clearInterval(interval)
  }, [runs, fetch])

  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  return { runs, total, totalPages, loading, error, refetch: fetch }
}

export function useRun(id: string | undefined) {
  const [run, setRun] = useState<Run | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const initialized = useRef(false)

  const fetchRun = useCallback(async () => {
    if (!id || id === 'undefined') return
    if (!initialized.current) setLoading(true)
    try {
      const { data } = await runApi.get(id)
      setRun(data)
      setError(null)
    } catch (e: unknown) {
      const err = e as { response?: { data?: { detail?: string } } }
      setError(err.response?.data?.detail || 'Run을 불러올 수 없습니다.')
    } finally {
      setLoading(false)
      initialized.current = true
    }
  }, [id])

  useEffect(() => {
    initialized.current = false
    fetchRun()
  }, [fetchRun])

  // running 상태면 3초마다 폴링, queued는 15초
  useEffect(() => {
    if (!run) return
    if (run.status === 'running') {
      const interval = setInterval(fetchRun, 3000)
      return () => clearInterval(interval)
    }
    if (run.status === 'queued') {
      const interval = setInterval(fetchRun, 15000)
      return () => clearInterval(interval)
    }
    // Plan AI 요약 생성 중이면 폴링 (Req 7.4) — run이 needs_confirmation/completed로
    // 전이한 뒤에도 요약이 채워질 때까지 갱신한다.
    if (run.plan_ai_summary_status === 'pending') {
      const interval = setInterval(fetchRun, 4000)
      return () => clearInterval(interval)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only re-run polling when status changes
  }, [run?.status, run?.plan_ai_summary_status, fetchRun])

  return { run, loading, error, refetch: fetchRun } as const
}
