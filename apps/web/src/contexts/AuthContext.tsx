/* eslint-disable react-refresh/only-export-components */
import { createContext, useState, useEffect, useCallback, type ReactNode } from 'react'
import { authApi } from '@/services/auth-api'
import { tokenManager } from '@/services/token-manager'
import type { User, AuthResponse } from '@/types'

export interface AuthState {
  isAuthenticated: boolean
  isLoading: boolean
  user: User | null
  must_change_password: boolean
  login: (username: string, password: string) => Promise<AuthResponse>
  loginWithGoogle: () => Promise<void>
  logout: () => void
  changePassword: (oldPassword: string, newPassword: string) => Promise<void>
  initializeAuth: () => Promise<void>
}

export const AuthContext = createContext<AuthState | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null)
  const [isLoading, setIsLoading] = useState(true)

  /**
   * Restore session on page load / refresh.
   * 1. If an access token is already in memory, just fetch user info.
   * 2. If a csrf_token cookie exists, attempt refresh via HttpOnly cookie.
   * 3. Otherwise, skip refresh entirely (no session to restore).
   */
  const initializeAuth = useCallback(async () => {
      try {
        // If there's already a token in memory, just fetch user info
        if (tokenManager.getAccessToken()) {
          const { data } = await authApi.me()
          setUser(data)
          return
        }

        // Check if csrf_token cookie exists (non-HttpOnly, readable by JS).
        // If it exists, a refresh_token cookie (HttpOnly) likely exists too,
        // so we can attempt a token refresh to restore the session.
        const hasCsrfCookie = document.cookie.includes('osi_csrf_token=')
        if (!hasCsrfCookie) {
          // No session cookies — user is not logged in, skip refresh
          setUser(null)
          return
        }

        // Attempt to restore session via refresh token cookie
        await tokenManager.waitForToken()
        const { data } = await authApi.me()
        setUser(data)
      } catch {
        tokenManager.clearTokens()
        setUser(null)
      } finally {
        setIsLoading(false)
      }
    }, [])

  // On mount, restore session via initializeAuth instead of localStorage
  useEffect(() => {
    initializeAuth()
  }, [initializeAuth])

  const login = useCallback(async (username: string, password: string): Promise<AuthResponse> => {
    const { data } = await authApi.login(username, password)
    // OTP가 필요한 경우 토큰/사용자를 설정하지 않고 응답만 반환
    if (data.otp_required) {
      return data
    }
    tokenManager.setAccessToken(data.access_token, data.expires_in)
    const fullUser: User = {
      ...data.user,
      must_change_password: data.must_change_password,
    }
    setUser(fullUser)
    return data
  }, [])

  /**
   * Start Google OAuth authentication flow.
   * Calls the providers API to get the Google authorization URL, then
   * redirects the browser to Google's consent screen.
   */
  const loginWithGoogle = useCallback(async () => {
    const baseUrl = import.meta.env.VITE_API_BASE_URL || '/api'
    window.location.href = `${baseUrl}/v1/auth/google/login`
  }, [])

  const logout = useCallback(() => {
    authApi.logout().catch(() => {})
    tokenManager.clearTokens()
    setUser(null)
  }, [])

  const changePassword = useCallback(async (oldPassword: string, newPassword: string) => {
    const { data } = await authApi.changePassword(oldPassword, newPassword)
    // 임시 비밀번호였던 토큰은 서버가 다른 API 를 막는다. 바꾼 뒤 받은 새 토큰으로 바꿔 쓴다.
    if (data?.access_token && data.expires_in) {
      tokenManager.setAccessToken(data.access_token, data.expires_in)
    }
    setUser((prev) => (prev ? { ...prev, must_change_password: false } : prev))
  }, [])

  return (
    <AuthContext.Provider
      value={{
        isAuthenticated: !!user,
        isLoading,
        user,
        must_change_password: user?.must_change_password ?? false,
        login,
        loginWithGoogle,
        logout,
        changePassword,
        initializeAuth,
      }}
    >
      {children}
    </AuthContext.Provider>
  )
}
