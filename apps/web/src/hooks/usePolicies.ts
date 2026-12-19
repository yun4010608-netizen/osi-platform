import { useCallback, useEffect, useState } from 'react'
import { adminApi } from '@/services/admin-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type { Policy, PolicyCreateRequest, PolicyUpdateRequest } from '@/types'

/** 정책 카탈로그 CRUD 훅 (useVCSProviders 패턴) — plan-policy-enforcement */
export function usePolicies() {
  const [policies, setPolicies] = useState<Policy[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [deleting, setDeleting] = useState(false)

  const fetch = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await adminApi.getPolicies()
      const list = Array.isArray(data) ? data : (data as { items?: Policy[] })?.items ?? []
      setPolicies(list)
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '정책 목록을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { fetch() }, [fetch])

  const getPolicy = useCallback(async (id: string): Promise<Policy> => {
    const { data } = await adminApi.getPolicy(id)
    return data
  }, [])

  const createPolicy = useCallback(async (payload: PolicyCreateRequest): Promise<Policy> => {
    setSaving(true)
    setError(null)
    try {
      const { data } = await adminApi.createPolicy(payload)
      await fetch()
      return data
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '정책 생성에 실패했습니다.'))
      throw e
    } finally {
      setSaving(false)
    }
  }, [fetch])

  const updatePolicy = useCallback(async (id: string, payload: PolicyUpdateRequest): Promise<Policy> => {
    setSaving(true)
    setError(null)
    try {
      const { data } = await adminApi.updatePolicy(id, payload)
      await fetch()
      return data
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '정책 수정에 실패했습니다.'))
      throw e
    } finally {
      setSaving(false)
    }
  }, [fetch])

  const deletePolicy = useCallback(async (id: string): Promise<void> => {
    setDeleting(true)
    setError(null)
    try {
      await adminApi.deletePolicy(id)
      await fetch()
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '정책 삭제에 실패했습니다.'))
      throw e
    } finally {
      setDeleting(false)
    }
  }, [fetch])

  return {
    policies,
    loading,
    error,
    saving,
    deleting,
    refetch: fetch,
    getPolicy,
    createPolicy,
    updatePolicy,
    deletePolicy,
  }
}
