import { useCallback, useEffect, useState } from 'react'
import { tokenApi } from '@/services/token-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type {
  TokenCreateRequest,
  TokenCreateResponse,
  TokenListItem,
  TokenUpdateRequest,
} from '@/types'

export function useApiTokens() {
  const [tokens, setTokens] = useState<TokenListItem[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const fetch = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await tokenApi.list()
      const list = Array.isArray(data) ? data : []
      list.sort((a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime())
      setTokens(list)
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, 'API 토큰 목록을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { fetch() }, [fetch])

  const createToken = useCallback(async (req: TokenCreateRequest): Promise<TokenCreateResponse> => {
    const { data } = await tokenApi.create(req)
    await fetch()
    return data
  }, [fetch])

  const revokeToken = useCallback(async (tokenId: string) => {
    await tokenApi.revoke(tokenId)
    await fetch()
  }, [fetch])

  const revokeExpired = useCallback(async (): Promise<number> => {
    const { data } = await tokenApi.revokeExpired()
    await fetch()
    return data.revoked_count
  }, [fetch])

  const updateDescription = useCallback(async (tokenId: string, description: string) => {
    await tokenApi.updateDescription(tokenId, description)
    await fetch()
  }, [fetch])

  const updateToken = useCallback(async (tokenId: string, req: TokenUpdateRequest) => {
    await tokenApi.update(tokenId, req)
    await fetch()
  }, [fetch])

  return {
    tokens,
    loading,
    error,
    refetch: fetch,
    createToken,
    revokeToken,
    revokeExpired,
    updateDescription,
    updateToken,
  }
}
