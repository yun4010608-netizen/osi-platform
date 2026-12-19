import { useCallback, useEffect, useState } from 'react'
import { workspaceApi } from '@/services/workspace-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type { Workspace } from '@/types'

const DEFAULT_PAGE_SIZE = 20

interface UseWorkspacesParams {
  projectId?: string
  name?: string
  status?: string
  /** 지금 잠긴 워크스페이스만 */
  locked?: boolean
  page?: number
  pageSize?: number
}

export function useWorkspaces(params: UseWorkspacesParams = {}) {
  const { projectId, name, status, locked, page = 1, pageSize = DEFAULT_PAGE_SIZE } = params
  const [workspaces, setWorkspaces] = useState<Workspace[]>([])
  const [total, setTotal] = useState(0)
  const [statusCounts, setStatusCounts] = useState<Record<string, number>>({})
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const fetch = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const apiParams: Record<string, string | number | boolean> = {
        limit: pageSize,
        offset: (page - 1) * pageSize,
      }
      if (projectId) apiParams.project_id = projectId
      if (name) apiParams.name = name
      if (status) apiParams.status = status
      if (locked) apiParams.locked = true
      const { data } = await workspaceApi.list(apiParams)
      setWorkspaces(data.workspaces ?? [])
      setTotal(data.total ?? 0)
      setStatusCounts(data.status_counts ?? {})
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '워크스페이스 목록을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [projectId, name, status, locked, page, pageSize])

  useEffect(() => { fetch() }, [fetch])

  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  return { workspaces, total, totalPages, statusCounts, loading, error, refetch: fetch }
}

export function useWorkspace(id: string | undefined) {
  const [workspace, setWorkspace] = useState<Workspace | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!id) return
    // eslint-disable-next-line react-hooks/set-state-in-effect -- data fetching pattern
    setLoading(true)
    workspaceApi.get(id)
      .then(({ data }) => setWorkspace(data))
      .catch((e: unknown) => setError(getApiErrorMessage(e, '워크스페이스를 불러올 수 없습니다.')))
      .finally(() => setLoading(false))
  }, [id])

  return { workspace, loading, error }
}
