import { useCallback, useEffect, useState } from 'react'
import { adminApi } from '@/services/admin-api'
import { authApi } from '@/services/auth-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type { AuthSettings, GoogleOAuthConfig, SAMLConfig } from '@/types'


export function useAuthSettings() {
  const [settings, setSettings] = useState<AuthSettings | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const fetch = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await adminApi.getAuthSettings()
      setSettings(data)
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '인증 설정을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { fetch() }, [fetch])

  const updateGoogle = useCallback(async (config: GoogleOAuthConfig) => {
    await adminApi.updateGoogleOAuth(config)
    await fetch()
  }, [fetch])

  const disableGoogle = useCallback(async () => {
    await adminApi.disableGoogleOAuth()
    await fetch()
  }, [fetch])

  const updateSAML = useCallback(async (config: SAMLConfig) => {
    await adminApi.updateSAML(config)
    await fetch()
  }, [fetch])

  const disableSAML = useCallback(async () => {
    await adminApi.disableSAML()
    await fetch()
  }, [fetch])

  const testSAML = useCallback(async () => {
    const { data } = await adminApi.testSAMLConnection()
    return data
  }, [])

  const updateLocalAuth = useCallback(async (enabled: boolean) => {
    await authApi.updateLocalAuth(enabled)
    await fetch()
  }, [fetch])

  const updateEmailWhitelist = useCallback(async (whitelist: string[]) => {
    await authApi.updateEmailWhitelist(whitelist)
    await fetch()
  }, [fetch])

  const updateSessionTimeout = useCallback(async (sessionTimeoutMinutes: number, refreshTokenExpireDays: number) => {
    await authApi.updateSessionTimeout(sessionTimeoutMinutes, refreshTokenExpireDays)
    await fetch()
  }, [fetch])

  return {
    settings, loading, error, refetch: fetch,
    updateGoogle, disableGoogle,
    updateSAML, disableSAML, testSAML,
    updateLocalAuth, updateEmailWhitelist, updateSessionTimeout,
  }
}
