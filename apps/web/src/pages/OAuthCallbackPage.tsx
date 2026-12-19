import { useEffect, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useAuth } from '@/hooks/useAuth'
import { tokenManager } from '@/services/token-manager'
import { authApi } from '@/services/auth-api'
import { OTPLoginStep } from '@/components/auth/OTPLoginStep'
import { AuthShell } from '@/components/auth/AuthShell'
import { OtpSetupInfo } from '@/components/auth/OtpSetupInfo'
import axios from 'axios'

const BASE_URL = import.meta.env.VITE_API_BASE_URL || '/api'

/**
 * OAuth callback page — handles the redirect from the Auth Service after
 * Google OAuth authentication completes.
 *
 * Flow:
 * 1. Extract `access_token` and `expires_in` from URL search params
 * 2. If `otp_required` is present, show OTP verification step
 * 3. Store the access token in TokenManager (memory only)
 * 4. Fetch user profile via /auth/me and update AuthContext
 * 5. Redirect to dashboard on success, or to /login with error on failure
 *
 * Requirements: 2.5
 */
export function OAuthCallbackPage() {
  const [searchParams] = useSearchParams()
  const navigate = useNavigate()
  const { initializeAuth } = useAuth()
  const didRun = useRef(false)

  // OTP state
  const [otpRequired, setOtpRequired] = useState(false)
  const [otpSetupRequired, setOtpSetupRequired] = useState(false)
  const [otpToken, setOtpToken] = useState('')
  const [otpError, setOtpError] = useState('')
  const [otpLoading, setOtpLoading] = useState(false)
  const [lockSeconds, setLockSeconds] = useState(0)
  const [otpSecret, setOtpSecret] = useState('')
  const [otpQrData, setOtpQrData] = useState('')

  useEffect(() => {
    if (didRun.current) return
    didRun.current = true

    const accessToken = searchParams.get('access_token')
    const expiresInRaw = searchParams.get('expires_in')
    const errorParam = searchParams.get('error')
    const otpRequiredParam = searchParams.get('otp_required')
    const otpSetupRequiredParam = searchParams.get('otp_setup_required')
    const otpTokenParam = searchParams.get('otp_token')

    if (errorParam) {
      navigate(`/login?error=${encodeURIComponent(errorParam)}`, { replace: true })
      return
    }

    // OTP가 필요한 경우 — tokenManager/interceptor를 우회하여 직접 호출
    if (otpRequiredParam === 'true' && otpTokenParam) {
      setOtpRequired(true)
      setOtpToken(otpTokenParam)
      if (otpSetupRequiredParam === 'true') {
        setOtpSetupRequired(true)
        axios
          .post(
            `${BASE_URL}/v1/auth/otp/setup`,
            {},
            { headers: { Authorization: `Bearer ${otpTokenParam}` } },
          )
          .then((res) => {
            setOtpSecret(res.data.secret)
            setOtpQrData(res.data.provisioning_uri || res.data.qr_data || '')
          })
          .catch(() => {
            navigate(
              '/login?error=' + encodeURIComponent('OTP 설정을 시작할 수 없습니다.'),
              { replace: true },
            )
          })
      }
      return
    }

    if (!accessToken) {
      navigate('/login?error=' + encodeURIComponent('인증 토큰이 없습니다.'), {
        replace: true,
      })
      return
    }

    const expiresIn = expiresInRaw ? Number(expiresInRaw) : 1800
    tokenManager.setAccessToken(accessToken, expiresIn)

    authApi
      .me()
      .then(() => initializeAuth())
      .then(() => {
        navigate('/', { replace: true })
      })
      .catch(() => {
        tokenManager.clearTokens()
        navigate(
          '/login?error=' + encodeURIComponent('사용자 정보 조회에 실패했습니다.'),
          { replace: true },
        )
      })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [searchParams])

  const handleOtpSubmit = async (code: string) => {
    setOtpError('')
    setOtpLoading(true)
    try {
      // OTP verify/validate도 interceptor 우회하여 직접 호출
      const endpoint = otpSetupRequired ? 'otp/verify' : 'otp/validate'
      const { data } = await axios.post(
        `${BASE_URL}/v1/auth/${endpoint}`,
        { otp_token: otpToken, code },
        { withCredentials: true },
      )
      tokenManager.setAccessToken(data.access_token, data.expires_in)
      await initializeAuth()
      navigate('/', { replace: true })
    } catch (err) {
      if (axios.isAxiosError(err)) {
        const detail =
          err.response?.data?.detail ?? '유효하지 않은 OTP 코드입니다.'
        const lockMatch = detail.match(/(\d+)초/)
        if (lockMatch) {
          setLockSeconds(parseInt(lockMatch[1], 10))
        }
        setOtpError(detail)
      } else {
        setOtpError('OTP 인증에 실패했습니다.')
      }
    } finally {
      setOtpLoading(false)
    }
  }

  if (otpRequired) {
    if (otpSetupRequired && otpSecret) {
      return (
        <AuthShell>
          <OtpSetupInfo secret={otpSecret} qrData={otpQrData} />
          <OTPLoginStep
            loading={otpLoading}
            error={otpError}
            onSubmit={handleOtpSubmit}
            lockSeconds={lockSeconds}
            showHeading={false}
          />
        </AuthShell>
      )
    }

    return (
      <AuthShell>
        <OTPLoginStep
          loading={otpLoading}
          error={otpError}
          onSubmit={handleOtpSubmit}
          lockSeconds={lockSeconds}
          onBack={() => navigate('/login', { replace: true })}
        />
      </AuthShell>
    )
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-background px-4">
      <p className="text-sm text-muted-foreground">인증 처리 중...</p>
    </div>
  )
}
