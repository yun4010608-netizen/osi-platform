import { useState, useEffect, useRef, type FormEvent } from 'react'
import { ArrowLeft, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { cn } from '@/lib/utils'

interface OTPLoginStepProps {
  loading: boolean
  error: string
  onSubmit: (code: string) => void
  lockSeconds?: number
  /** "다른 계정" 으로 돌아가기 (없으면 버튼을 숨긴다) */
  onBack?: () => void
  /** 제목과 설명을 함께 그린다 (OTP 설정 화면은 자기 제목이 있어 끈다) */
  showHeading?: boolean
}

const CODE_LENGTH = 6

/** 로그인 시 2단계 인증 코드 입력. 6칸은 보이는 모양일 뿐, 실제 입력은 하나라 붙여넣기·자동 완성이 된다. */
export function OTPLoginStep({ loading, error, onSubmit, lockSeconds = 0, onBack, showHeading = true }: OTPLoginStepProps) {
  const [code, setCode] = useState('')
  const [isRecoveryMode, setIsRecoveryMode] = useState(false)
  const [remaining, setRemaining] = useState(lockSeconds)
  const [focused, setFocused] = useState(false)
  const timerRef = useRef<ReturnType<typeof setInterval> | null>(null)

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- syncing prop to state for countdown timer
    setRemaining(lockSeconds)
    if (lockSeconds > 0) {
      timerRef.current = setInterval(() => {
        setRemaining(prev => {
          if (prev <= 1) {
            if (timerRef.current) clearInterval(timerRef.current)
            return 0
          }
          return prev - 1
        })
      }, 1000)
    }
    return () => { if (timerRef.current) clearInterval(timerRef.current) }
  }, [lockSeconds])

  const isLocked = remaining > 0
  const ready = isRecoveryMode ? code.trim().length > 0 : code.length === CODE_LENGTH

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!ready || loading || isLocked) return
    onSubmit(code.trim())
  }

  return (
    <div className="flex flex-col gap-6">
      {onBack && (
        <button
          type="button"
          onClick={onBack}
          className="-ml-1.5 inline-flex h-9 items-center gap-1.5 self-start rounded-lg pl-1.5 pr-2.5 text-[13px] text-ink-2 hover:bg-muted dark:text-muted-foreground"
        >
          <ArrowLeft className="h-4 w-4" strokeWidth={2} />
          다른 계정
        </button>
      )}
      {showHeading && (
        <div className="flex flex-col gap-1.5">
          <h1 className="text-[28px] font-semibold tracking-[-0.02em]">2단계 인증</h1>
          <p className="text-muted-foreground">
            {isRecoveryMode ? '저장해 둔 복구 코드를 입력하세요' : '인증 앱에 표시된 6자리 코드를 입력하세요'}
          </p>
        </div>
      )}

      <form onSubmit={handleSubmit} className="flex flex-col gap-4">
        {isRecoveryMode ? (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="otp-input">복구 코드</Label>
            <Input
              id="otp-input"
              type="text"
              value={code}
              onChange={e => setCode(e.target.value)}
              placeholder="복구 코드 입력"
              disabled={loading || isLocked}
              autoComplete="off"
              autoFocus
              className="h-11"
            />
          </div>
        ) : (
          <div className="relative">
            <Label htmlFor="otp-input" className="sr-only">OTP 인증 코드</Label>
            <input
              id="otp-input"
              type="text"
              inputMode="numeric"
              autoComplete="one-time-code"
              maxLength={CODE_LENGTH}
              value={code}
              onChange={e => setCode(e.target.value.replace(/\D/g, '').slice(0, CODE_LENGTH))}
              onFocus={() => setFocused(true)}
              onBlur={() => setFocused(false)}
              disabled={loading || isLocked}
              autoFocus
              className="absolute inset-0 z-10 h-full w-full cursor-text opacity-0 disabled:cursor-not-allowed"
            />
            <div aria-hidden="true" className="grid grid-cols-6 gap-2">
              {Array.from({ length: CODE_LENGTH }).map((_, i) => {
                const digit = code[i]
                const active = focused && i === Math.min(code.length, CODE_LENGTH - 1)
                return (
                  <span
                    key={i}
                    className={cn(
                      'flex h-[54px] min-w-0 items-center justify-center rounded-[9px] bg-card font-mono text-[22px]',
                      active ? 'border-2 border-info' : digit ? 'border-[1.5px] border-foreground' : 'border border-input',
                      (loading || isLocked) && 'opacity-60',
                    )}
                  >
                    {digit ?? ''}
                  </span>
                )
              })}
            </div>
          </div>
        )}

        {isLocked && (
          <p role="alert" className="text-sm text-danger">
            OTP 검증이 일시적으로 차단되었습니다. {remaining}초 후 재시도하세요.
          </p>
        )}
        {error && !isLocked && (
          <p role="alert" className="text-sm text-danger">{error}</p>
        )}

        <Button type="submit" className="h-[46px] font-semibold" disabled={loading || !ready || isLocked}>
          {loading && <Loader2 className="h-4 w-4 animate-spin" />}
          확인
        </Button>
        <button
          type="button"
          className="self-center text-[13px] text-[#1E47C2] hover:text-foreground dark:text-info"
          onClick={() => { setIsRecoveryMode(!isRecoveryMode); setCode('') }}
        >
          {isRecoveryMode ? '인증 앱 코드로 로그인' : '복구 코드로 로그인'}
        </button>
      </form>
    </div>
  )
}
