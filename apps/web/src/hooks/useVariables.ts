import { useCallback, useEffect, useState } from 'react'
import { workspaceApi } from '@/services/workspace-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type { Variable, VariableCreate, VariableUpdate } from '@/types'

export function useVariables(workspaceId: string) {
  const [variables, setVariables] = useState<Variable[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [deleting, setDeleting] = useState(false)

  const fetch = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await workspaceApi.listVariables(workspaceId)
      const list = Array.isArray(data) ? data : (data as { items?: Variable[] })?.items ?? []
      setVariables(list)
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '변수 목록을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [workspaceId])

  useEffect(() => { fetch() }, [fetch])

  const createVariable = useCallback(async (data: VariableCreate): Promise<Variable> => {
    setSaving(true)
    setError(null)
    try {
      const { data: created } = await workspaceApi.createVariable(workspaceId, data)
      await fetch()
      return created
    } catch (e: unknown) {
      const msg = getApiErrorMessage(e, '변수 생성에 실패했습니다.')
      setError(msg)
      throw e
    } finally {
      setSaving(false)
    }
  }, [workspaceId, fetch])

  const updateVariable = useCallback(async (variableId: string, data: VariableUpdate): Promise<Variable> => {
    setSaving(true)
    setError(null)
    try {
      const { data: updated } = await workspaceApi.updateVariable(workspaceId, variableId, data)
      await fetch()
      return updated
    } catch (e: unknown) {
      const msg = getApiErrorMessage(e, '변수 수정에 실패했습니다.')
      setError(msg)
      throw e
    } finally {
      setSaving(false)
    }
  }, [workspaceId, fetch])

  const deleteVariable = useCallback(async (variableId: string): Promise<void> => {
    setDeleting(true)
    setError(null)
    try {
      await workspaceApi.deleteVariable(workspaceId, variableId)
      await fetch()
    } catch (e: unknown) {
      const msg = getApiErrorMessage(e, '변수 삭제에 실패했습니다.')
      setError(msg)
      throw e
    } finally {
      setDeleting(false)
    }
  }, [workspaceId, fetch])

  return {
    variables,
    loading,
    error,
    saving,
    deleting,
    refetch: fetch,
    createVariable,
    updateVariable,
    deleteVariable,
  }
}
