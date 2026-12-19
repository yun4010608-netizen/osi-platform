import { useCallback, useEffect, useState } from 'react'
import { userApi } from '@/services/user-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type { UserListItem } from '@/types'

export function useUsers() {
  const [users, setUsers] = useState<UserListItem[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const fetch = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await userApi.list()
      setUsers(Array.isArray(data) ? data : [])
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '사용자 목록을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { fetch() }, [fetch])

  return { users, loading, error, refetch: fetch }
}
