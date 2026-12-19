import { useCallback, useEffect, useRef, useState } from 'react'
import { orgApi } from '@/services/org-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type { Organization, OrgMember } from '@/types'

export function useOrganization() {
  const [org, setOrg] = useState<Organization | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  // 다시 읽을 때는 화면을 자리표시로 바꾸지 않는다 (처음 한 번만 loading)
  const loaded = useRef(false)

  const fetch = useCallback(async () => {
    if (!loaded.current) setLoading(true)
    setError(null)
    try {
      const { data } = await orgApi.getCurrent()
      setOrg(data)
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, 'Organization을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
      loaded.current = true
    }
  }, [])

  useEffect(() => { fetch() }, [fetch])

  return { org, loading, error, refetch: fetch }
}

export function useOrgMembers() {
  const [members, setMembers] = useState<OrgMember[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const fetch = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await orgApi.listMembers()
      setMembers(Array.isArray(data) ? data : [])
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '멤버 목록을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { fetch() }, [fetch])

  return { members, loading, error, refetch: fetch }
}
