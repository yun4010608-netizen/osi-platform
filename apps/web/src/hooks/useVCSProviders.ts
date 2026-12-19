import { useCallback, useEffect, useState } from 'react'
import { adminApi } from '@/services/admin-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type {
  VCSProvider,
  VCSProviderCreateRequest,
  VCSProviderUpdateRequest,
  VCSConnectionTestResult,
} from '@/types'

export function useVCSProviders() {
  const [providers, setProviders] = useState<VCSProvider[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [testing, setTesting] = useState(false)

  const fetch = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await adminApi.getVCSProviders()
      const list = Array.isArray(data) ? data : (data as { items?: VCSProvider[] })?.items ?? []
      setProviders(list)
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, 'VCS Provider 목록을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { fetch() }, [fetch])

  const getProvider = useCallback(async (id: string): Promise<VCSProvider> => {
    const { data } = await adminApi.getVCSProvider(id)
    return data
  }, [])

  const createProvider = useCallback(async (payload: VCSProviderCreateRequest): Promise<VCSProvider> => {
    setSaving(true)
    setError(null)
    try {
      const { data } = await adminApi.createVCSProvider(payload)
      await fetch()
      return data
    } catch (e: unknown) {
      const msg = getApiErrorMessage(e, 'VCS Provider 생성에 실패했습니다.')
      setError(msg)
      throw e
    } finally {
      setSaving(false)
    }
  }, [fetch])

  const updateProvider = useCallback(async (id: string, payload: VCSProviderUpdateRequest): Promise<VCSProvider> => {
    setSaving(true)
    setError(null)
    try {
      const { data } = await adminApi.updateVCSProvider(id, payload)
      await fetch()
      return data
    } catch (e: unknown) {
      const msg = getApiErrorMessage(e, 'VCS Provider 수정에 실패했습니다.')
      setError(msg)
      throw e
    } finally {
      setSaving(false)
    }
  }, [fetch])

  const deleteProvider = useCallback(async (id: string): Promise<void> => {
    setDeleting(true)
    setError(null)
    try {
      await adminApi.deleteVCSProvider(id)
      await fetch()
    } catch (e: unknown) {
      const msg = getApiErrorMessage(e, 'VCS Provider 삭제에 실패했습니다.')
      setError(msg)
      throw e
    } finally {
      setDeleting(false)
    }
  }, [fetch])

  const testConnection = useCallback(async (id: string): Promise<VCSConnectionTestResult> => {
    setTesting(true)
    try {
      const { data } = await adminApi.testVCSConnection(id)
      return data
    } finally {
      setTesting(false)
    }
  }, [])

  return {
    providers,
    loading,
    error,
    saving,
    deleting,
    testing,
    refetch: fetch,
    getProvider,
    createProvider,
    updateProvider,
    deleteProvider,
    testConnection,
  }
}
