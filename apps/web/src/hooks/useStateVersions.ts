import { useCallback, useRef, useState } from 'react'
import { workspaceApi } from '@/services/workspace-api'
import { getApiErrorMessage, getApiErrorStatus } from '@/utils/api-error'
import type { StateVersion, StateVersionDetail } from '@/types'

type LastCall =
  | { type: 'fetchVersions'; workspaceId: string }
  | { type: 'fetchVersionContent'; workspaceId: string; versionId: string }

export function useStateVersions() {
  const [versions, setVersions] = useState<StateVersion[]>([])
  const [selectedVersion, setSelectedVersion] = useState<StateVersionDetail | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  // State 파일이 아직 없음 (서버 404 "State not found"): 오류가 아니라 빈 상태로 보여 준다
  const [missing, setMissing] = useState(false)
  const lastCallRef = useRef<LastCall | null>(null)

  const fetchVersions = useCallback(async (workspaceId: string) => {
    setLoading(true)
    setError(null)
    setMissing(false)
    lastCallRef.current = { type: 'fetchVersions', workspaceId }
    try {
      const { data } = await workspaceApi.listStateVersions(workspaceId)
      const raw = Array.isArray(data) ? data : (data as { versions?: unknown[] })?.versions ?? []
      const list = Array.isArray(raw) ? raw : []
      const sorted = [...list].sort(
        (a, b) => new Date((b as StateVersion).created_at).getTime() - new Date((a as StateVersion).created_at).getTime(),
      )
      // 백엔드에 version_number가 없으면 인덱스로 생성 (최신=가장 큰 번호)
      const withNumbers = sorted.map((v: unknown, idx: number) => {
        const ver = v as Record<string, unknown>
        return {
          ...ver,
          version_number: ver.version_number ?? sorted.length - idx,
          serial: ver.serial ?? 0,
          run_id: ver.run_id ?? '',
        } as StateVersion
      })
      setVersions(withNumbers)
    } catch (e: unknown) {
      if (getApiErrorStatus(e) === 404) {
        setVersions([])
        setMissing(true)
      } else {
        setError(getApiErrorMessage(e, 'State 버전 목록을 불러올 수 없습니다.'))
      }
    } finally {
      setLoading(false)
    }
  }, [])

  const fetchVersionContent = useCallback(async (workspaceId: string, versionId: string) => {
    setLoading(true)
    setError(null)
    setMissing(false)
    lastCallRef.current = { type: 'fetchVersionContent', workspaceId, versionId }
    try {
      const { data } = await workspaceApi.getStateVersion(workspaceId, versionId)
      // 백엔드 StateResponse: { data: string(JSON), version_id, serial, lineage, ... }
      // 프론트 StateVersionDetail: { state: Record<string, unknown>, ... }
      const raw = data as unknown as Record<string, unknown>
      let stateObj: Record<string, unknown> = {}
      if (typeof raw.data === 'string') {
        try { stateObj = JSON.parse(raw.data) } catch { stateObj = {} }
      } else if (raw.data && typeof raw.data === 'object') {
        stateObj = raw.data as Record<string, unknown>
      } else if (raw.state && typeof raw.state === 'object') {
        stateObj = raw.state as Record<string, unknown>
      }
      setSelectedVersion({
        id: (raw.version_id as string) || versionId,
        workspace_id: (raw.workspace_id as string) || workspaceId,
        version_number: (raw.serial as number) ?? 0,
        serial: (raw.serial as number) ?? 0,
        run_id: (raw.run_id as string) || '',
        created_at: (raw.created_at as string) || '',
        state: stateObj,
      })
    } catch (e: unknown) {
      if (getApiErrorStatus(e) === 404) {
        setSelectedVersion(null)
        setMissing(true)
      } else {
        setError(getApiErrorMessage(e, 'State 버전 내용을 불러올 수 없습니다.'))
      }
    } finally {
      setLoading(false)
    }
  }, [])

  const downloadState = useCallback(async (workspaceId: string, versionId: string) => {
    try {
      const { data } = await workspaceApi.downloadStateVersion(workspaceId, versionId)
      const url = URL.createObjectURL(data)
      const a = document.createElement('a')
      a.href = url
      a.download = `state-${versionId}.json`
      document.body.appendChild(a)
      a.click()
      document.body.removeChild(a)
      URL.revokeObjectURL(url)
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, 'State 파일을 다운로드할 수 없습니다.'))
    }
  }, [])

  const retry = useCallback(() => {
    const last = lastCallRef.current
    if (!last) return
    if (last.type === 'fetchVersions') {
      fetchVersions(last.workspaceId)
    } else if (last.type === 'fetchVersionContent') {
      fetchVersionContent(last.workspaceId, last.versionId)
    }
  }, [fetchVersions, fetchVersionContent])

  return {
    versions,
    selectedVersion,
    loading,
    error,
    missing,
    fetchVersions,
    fetchVersionContent,
    downloadState,
    retry,
  }
}
