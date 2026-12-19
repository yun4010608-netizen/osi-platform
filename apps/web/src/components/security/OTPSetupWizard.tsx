import { useState } from 'react'
import { Loader2 } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { RecoveryCodeDisplay } from './RecoveryCodeDisplay'
import { authApi } from '@/services/auth-api'
import { useToast } from '@/hooks/use-toast'
import { getApiErrorMessage } from '@/utils/api-error'

interface OTPSetupWizardProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onComplete?: () => void
}

type Step = 'qr' | 'verify' | 'recovery'

/** OTP 설정 위저드 (QR → 코드 입력 → 복구 코드) */
export function OTPSetupWizard({ open, onOpenChange, onComplete }: OTPSetupWizardProps) {
  const { toast } = useToast()
  const [step, setStep] = useState<Step>('qr')
  const [qrUri, setQrUri] = useState('')
  const [secret, setSecret] = useState('')
  const [code, setCode] = useState('')
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  const handleOpen = async () => {
    setStep('qr')
    setCode('')
    setError('')
    setRecoveryCodes([])
    setLoading(true)
    try {
      const { data } = await authApi.setupOtp()
      setQrUri(data.qr_uri)
      setSecret(data.secret)
    } catch (e) {
      toast({ variant: 'destructive', title: 'OTP 설정 실패', description: getApiErrorMessage(e, 'OTP 설정을 시작할 수 없습니다.') })
      onOpenChange(false)
    } finally {
      setLoading(false)
    }
  }

  const handleVerify = async () => {
    if (code.length !== 6) {
      setError('6자리 코드를 입력하세요.')
      return
    }
    setError('')
    setLoading(true)
    try {
      const { data } = await authApi.verifyOtp('', code)
      setRecoveryCodes((data as unknown as { recovery_codes?: string[] }).recovery_codes ?? [])
      setStep('recovery')
      toast({ title: 'OTP가 활성화되었습니다.' })
    } catch (e) {
      setError(getApiErrorMessage(e, '유효하지 않은 OTP 코드입니다.'))
    } finally {
      setLoading(false)
    }
  }

  const handleClose = () => {
    if (step === 'recovery') onComplete?.()
    onOpenChange(false)
  }

  return (
    <Dialog
      open={open}
      onOpenChange={v => {
        if (v) handleOpen()
        else handleClose()
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>OTP 2차 인증 설정</DialogTitle>
          <DialogDescription>
            {step === 'qr' && '인증 앱(Google Authenticator 등)으로 QR 코드를 스캔하세요.'}
            {step === 'verify' && '인증 앱에 표시된 6자리 코드를 입력하세요.'}
            {step === 'recovery' && '복구 코드를 안전한 곳에 보관하세요.'}
          </DialogDescription>
        </DialogHeader>

        {loading && step === 'qr' ? (
          <div className="flex justify-center py-8">
            <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
          </div>
        ) : step === 'qr' ? (
          <div className="space-y-4">
            {qrUri && (
              <div className="flex justify-center">
                {/* 브라우저 안에서 그린다 (otpauth 주소의 TOTP 시크릿을 외부로 보내지 않는다) */}
                <QRCodeSVG
                  value={qrUri}
                  size={192}
                  marginSize={2}
                  title="OTP QR Code"
                  role="img"
                  aria-label="OTP QR Code"
                  className="rounded-md border bg-white"
                />
              </div>
            )}
            <div className="space-y-1">
              <Label>수동 입력 키</Label>
              <div className="rounded-md border bg-muted/50 px-3 py-2 font-mono text-sm select-all break-all">
                {secret}
              </div>
            </div>
            <DialogFooter>
              <Button variant="outline" onClick={handleClose}>취소</Button>
              <Button onClick={() => setStep('verify')}>다음</Button>
            </DialogFooter>
          </div>
        ) : step === 'verify' ? (
          <div className="space-y-4">
            <div className="space-y-2">
              <Label htmlFor="otp-code">인증 코드</Label>
              <Input
                id="otp-code"
                type="text"
                inputMode="numeric"
                maxLength={6}
                placeholder="000000"
                value={code}
                onChange={e => setCode(e.target.value.replace(/\D/g, '').slice(0, 6))}
                disabled={loading}
                autoFocus
              />
              {error && <p className="text-sm text-destructive">{error}</p>}
            </div>
            <DialogFooter>
              <Button variant="outline" onClick={() => setStep('qr')} disabled={loading}>이전</Button>
              <Button onClick={handleVerify} disabled={loading || code.length !== 6}>
                {loading && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                확인
              </Button>
            </DialogFooter>
          </div>
        ) : (
          <div className="space-y-4">
            <RecoveryCodeDisplay codes={recoveryCodes} />
            <DialogFooter>
              <Button onClick={handleClose}>완료</Button>
            </DialogFooter>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}
