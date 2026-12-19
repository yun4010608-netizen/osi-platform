import { useCallback, useEffect, useState } from 'react'
import { teamApi } from '@/services/team-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type { Team } from '@/types'

export function useTeams() {
  const [teams, setTeams] = useState<Team[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const fetch = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await teamApi.list()
      setTeams(Array.isArray(data) ? data : [])
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '팀 목록을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { fetch() }, [fetch])

  return { teams, loading, error, refetch: fetch }
}
