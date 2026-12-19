import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { Loader2 } from 'lucide-react'
import { useAuth } from '@/hooks/useAuth'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { OTPLoginStep } from './OTPLoginStep'
import { OtpSetupInfo } from './OtpSetupInfo'
import { authApi } from '@/services/auth-api'
import { tokenManager } from '@/services/token-manager'
import axios from 'axios'

interface LoginFormProps {
  /** 2단계 인증 화면으로 넘어가거나 돌아올 때 (로그인 페이지가 제목 · 소셜 로그인을 숨긴다) */
  onOtpChange?: (active: boolean) => void
}

/** 로컬 로그인 폼 (OTP 지원) */
export function LoginForm({ onOtpChange }: LoginFormProps = {}) {
  const { login, initializeAuth } = useAuth()
  const navigate = useNavigate()

  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  // OTP state
  const [otpRequired, setOtpRequiredState] = useState(false)
  const [otpSetupRequired, setOtpSetupRequired] = useState(false)
  const [otpToken, setOtpToken] = useState('')
  const [otpError, setOtpError] = useState('')
  const [otpLoading, setOtpLoading] = useState(false)
  const [lockSeconds, setLockSeconds] = useState(0)
  const [otpSecret, setOtpSecret] = useState('')
  const [otpQrData, setOtpQrData] = useState('')

  const setOtpRequired = (active: boolean) => {
    setOtpRequiredState(active)
    onOtpChange?.(active)
  }

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    setLoading(true)

    try {
      const response = await login(username, password)
      // Check if OTP is required (login returns otp_required in response)
      const data = response as { otp_required?: boolean; otp_setup_required?: boolean; otp_token?: string }
      if (data.otp_required && data.otp_token) {
        setOtpToken(data.otp_token)
        if (data.otp_setup_required) {
          // OTP 미등록 → 설정 화면으로
          setOtpSetupRequired(true)
          setOtpRequired(true)
          // OTP 설정 시작 API 호출
          try {
            tokenManager.setAccessToken(data.otp_token, 300)
            const setupRes = await authApi.setupOtp()
            setOtpSecret(setupRes.data.secret)
            setOtpQrData(setupRes.data.provisioning_uri || setupRes.data.qr_data || '')
          } catch {
            setError('OTP 설정을 시작할 수 없습니다.')
          }
        } else {
          // OTP 등록 완료 → 코드 입력 화면으로
          setOtpRequired(true)
        }
        return
      }
      navigate('/', { replace: true })
    } catch (err) {
      if (axios.isAxiosError(err)) {
        const data = err.response?.data
        // Backend may return otp_required in the response body
        if (data?.otp_required && data?.otp_token) {
          setOtpRequired(true)
          setOtpToken(data.otp_token)
          return
        }
        if (!err.response) {
          // 응답이 없다: 서버가 꺼졌거나, 주소가 다르거나, 브라우저가 막았다 (CORS)
          setError('서버에 닿지 못했습니다. 주소와 서버 상태를 확인하세요.')
        } else if (err.response.status === 401) {
          setError(typeof data?.detail === 'string' ? data.detail : '사용자 이름이나 비밀번호가 맞지 않습니다.')
        } else {
          setError(typeof data?.detail === 'string' ? data.detail : '로그인에 실패했습니다. 잠시 뒤 다시 시도하세요.')
        }
      } else {
        setError('로그인에 실패했습니다.')
      }
    } finally {
      setLoading(false)
    }
  }

  const handleOtpSubmit = async (code: string) => {
    setOtpError('')
    setOtpLoading(true)
    try {
      // OTP 설정 중이면 verify, 이미 등록된 경우 validate
      const apiCall = otpSetupRequired
        ? authApi.verifyOtp(otpToken, code)
        : authApi.validateOtp(otpToken, code)
      const { data } = await apiCall
      tokenManager.setAccessToken(data.access_token, data.expires_in)
      await initializeAuth()
      navigate('/', { replace: true })
    } catch (err) {
      if (axios.isAxiosError(err)) {
        const detail = err.response?.data?.detail ?? '유효하지 않은 OTP 코드입니다.'
        // Parse lock seconds from error if present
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

  // 다른 계정으로: OTP 단계에서 비밀번호 단계로 돌아간다 (받아 둔 OTP 토큰은 버린다)
  const handleBack = () => {
    setOtpRequired(false)
    setOtpSetupRequired(false)
    setOtpToken('')
    setOtpError('')
    setOtpSecret('')
    setOtpQrData('')
    setPassword('')
    setError('')
  }

  if (otpRequired) {
    if (otpSetupRequired && otpSecret) {
      return (
        <div className="flex flex-col gap-6">
          <OtpSetupInfo secret={otpSecret} qrData={otpQrData} />
          <OTPLoginStep
            loading={otpLoading}
            error={otpError}
            onSubmit={handleOtpSubmit}
            lockSeconds={lockSeconds}
            showHeading={false}
          />
        </div>
      )
    }
    return (
      <OTPLoginStep
        loading={otpLoading}
        error={otpError || error}
        onSubmit={handleOtpSubmit}
        lockSeconds={lockSeconds}
        onBack={handleBack}
      />
    )
  }

  return (
    <form onSubmit={handleSubmit} className="flex flex-col gap-3.5">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="username">사용자 이름</Label>
        <Input
          id="username"
          type="text"
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          required
          disabled={loading}
          autoComplete="username"
          className="h-11"
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="password">비밀번호</Label>
        <Input
          id="password"
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          required
          disabled={loading}
          autoComplete="current-password"
          className="h-11"
        />
      </div>
      {error && (
        <p role="alert" className="text-sm text-danger">{error}</p>
      )}
      <Button type="submit" className="mt-1 h-[46px] font-semibold" disabled={loading}>
        {loading && <Loader2 className="h-4 w-4 animate-spin" />}
        로그인
      </Button>
    </form>
  )
}
