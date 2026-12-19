import { useEffect, useState } from 'react'
import { Navigate, useSearchParams } from 'react-router-dom'
import { useAuth } from '@/hooks/useAuth'
import { authApi } from '@/services/auth-api'
import { AuthShell } from '@/components/auth/AuthShell'
import { LoginForm } from '@/components/auth/LoginForm'
import { OAuthButtons } from '@/components/auth/OAuthButtons'
import type { AuthProvider } from '@/types'

/** 로그인 페이지: 외부 계정 → 또는 계정으로 → (2단계 인증) */
export function LoginPage() {
  const { isAuthenticated, isLoading } = useAuth()
  const [providers, setProviders] = useState<AuthProvider[]>([])
  const [localAuthEnabled, setLocalAuthEnabled] = useState(true)
  const [providersLoaded, setProvidersLoaded] = useState(false)
  const [otpStep, setOtpStep] = useState(false)
  // OAuth 콜백이 실패하면 /login?error=... 로 돌아온다
  const [searchParams] = useSearchParams()
  const redirectError = searchParams.get('error')

  useEffect(() => {
    authApi
      .getProviders()
      .then(({ data }) => {
        setProviders(data.providers)
        setLocalAuthEnabled(data.local_auth_enabled)
      })
      .catch(() => {
        // On error, default to showing local login only
        setProviders([])
        setLocalAuthEnabled(true)
      })
      .finally(() => setProvidersLoaded(true))
  }, [])

  if (isLoading) return null

  if (isAuthenticated) {
    return <Navigate to="/" replace />
  }

  const showGoogleLogin = providersLoaded && providers.some((p) => p.name === 'google')

  return (
    <AuthShell>
      {!otpStep && (
        <div className="flex flex-col gap-1.5">
          <h1 className="text-[28px] font-semibold tracking-[-0.02em]">로그인</h1>
          <p className="text-muted-foreground">계정에 로그인하세요</p>
        </div>
      )}
      {!otpStep && redirectError && (
        <p role="alert" className="rounded-lg border border-danger-line bg-danger-bg px-3 py-2.5 text-[13px] text-danger">
          {redirectError}
        </p>
      )}
      {!otpStep && showGoogleLogin && <OAuthButtons providers={providers} />}
      {!otpStep && showGoogleLogin && localAuthEnabled && (
        <div className="flex items-center gap-3 text-xs text-muted-foreground">
          <span className="h-px flex-1 bg-line dark:bg-border" />
          또는 계정으로
          <span className="h-px flex-1 bg-line dark:bg-border" />
        </div>
      )}
      {localAuthEnabled && <LoginForm onOtpChange={setOtpStep} />}
    </AuthShell>
  )
}
