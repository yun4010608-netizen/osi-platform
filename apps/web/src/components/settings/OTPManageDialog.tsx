import { useState, useEffect, useCallback } from 'react'
import { Loader2 } from 'lucide-react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { OTPStatusBadge } from './OTPStatusBadge'
import { userApi } from '@/services/user-api'
import { useToast } from '@/hooks/use-toast'
import { getApiErrorMessage } from '@/utils/api-error'
import type { UserListItem, OTPStatus } from '@/types'
import { serverTime } from '@/lib/run-display'

interface OTPManageDialogProps {
  open: boolean
  onClose: () => void
  user: UserListItem | null
  onUpdated: () => void
}

type ConfirmAction = 'reset' | 'delete' | null

/** 관리자 OTP 관리 다이얼로그 */
export function OTPManageDialog({ open, onClose, user, onUpdated }: OTPManageDialogProps) {
  const { toast } = useToast()
  const [status, setStatus] = useState<OTPStatus | null>(null)
  const [loading, setLoading] = useState(false)
  const [actionLoading, setActionLoading] = useState(false)
  const [confirmAction, setConfirmAction] = useState<ConfirmAction>(null)
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null)

  const fetchStatus = useCallback(async () => {
    if (!user) return
    setLoading(true)
    try {
      const { data } = await userApi.getOtpStatus(user.username)
      setStatus(data)
    } catch {
      setStatus(null)
    } finally {
      setLoading(false)
    }
  }, [user])

  useEffect(() => {
    if (open && user) {
      setConfirmAction(null)
      setRecoveryCodes(null)
      fetchStatus()
    }
  }, [open, user, fetchStatus])

  const handleReset = async () => {
    if (!user) return
    setActionLoading(true)
    try {
      const { data } = await userApi.resetOtp(user.username)
      const codes = (data as { recovery_codes?: string[] })?.recovery_codes
      if (codes) setRecoveryCodes(codes)
      toast({ title: 'OTP가 재발급되었습니다.' })
      setConfirmAction(null)
      fetchStatus()
      onUpdated()
    } catch (e) {
      toast({ variant: 'destructive', title: 'OTP 재발급 실패', description: getApiErrorMessage(e, 'OTP 재발급에 실패했습니다.') })
    } finally {
      setActionLoading(false)
    }
  }

  const handleDelete = async () => {
    if (!user) return
    setActionLoading(true)
    try {
      await userApi.deleteOtp(user.username)
      toast({ title: 'OTP가 삭제되었습니다.' })
      setConfirmAction(null)
      fetchStatus()
      onUpdated()
    } catch (e) {
      toast({ variant: 'destructive', title: 'OTP 삭제 실패', description: getApiErrorMessage(e, 'OTP 삭제에 실패했습니다.') })
    } finally {
      setActionLoading(false)
    }
  }

  const handleToggleEnabled = async () => {
    if (!user || !status) return
    setActionLoading(true)
    try {
      if (status.otp_enabled) {
        await userApi.disableOtp(user.username)
        toast({ title: 'OTP가 비활성화되었습니다.' })
      } else {
        await userApi.enableOtp(user.username)
        toast({ title: 'OTP가 활성화되었습니다.' })
      }
      fetchStatus()
      onUpdated()
    } catch (e) {
      toast({ variant: 'destructive', title: '상태 변경 실패', description: getApiErrorMessage(e, 'OTP 상태 변경에 실패했습니다.') })
    } finally {
      setActionLoading(false)
    }
  }

  // 서버 시각은 UTC 인데 시간대 표시가 없을 수 있다 (그냥 읽으면 9시간 틀린다)
  const formatDate = (d: string | null) => d ? new Date(serverTime(d)).toLocaleString('ko-KR') : '-'

  // Confirm dialog for reset/delete
  if (confirmAction) {
    return (
      <Dialog open={open} onOpenChange={v => { if (!v) { setConfirmAction(null); onClose() } }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {confirmAction === 'reset' ? 'OTP 재발급 확인' : 'OTP 삭제 확인'}
            </DialogTitle>
            <DialogDescription>
              {confirmAction === 'reset'
                ? '기존 OTP를 폐기하고 새로운 OTP를 발급합니다. 사용자는 OTP를 다시 설정해야 합니다.'
                : 'OTP 삭제 시 해당 사용자의 2차 인증이 해제됩니다.'}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setConfirmAction(null)} disabled={actionLoading}>
              취소
            </Button>
            <Button
              variant="destructive"
              onClick={confirmAction === 'reset' ? handleReset : handleDelete}
              disabled={actionLoading}
            >
              {actionLoading && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
              {confirmAction === 'reset' ? '재발급' : '삭제'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    )
  }

  // Recovery codes display after reset
  if (recoveryCodes) {
    return (
      <Dialog open={open} onOpenChange={v => { if (!v) { setRecoveryCodes(null); onClose() } }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>새 복구 코드</DialogTitle>
            <DialogDescription>아래 복구 코드를 안전한 곳에 보관하세요.</DialogDescription>
          </DialogHeader>
          <div className="rounded-md border bg-muted/50 p-4 font-mono text-sm space-y-1">
            {recoveryCodes.map((code, i) => (
              <div key={i}>{code}</div>
            ))}
          </div>
          <DialogFooter>
            <Button onClick={() => { setRecoveryCodes(null); onClose() }}>닫기</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    )
  }

  return (
    <Dialog open={open} onOpenChange={v => { if (!v) onClose() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>OTP 관리</DialogTitle>
          <DialogDescription>{user?.username} ({user?.email})</DialogDescription>
        </DialogHeader>

        {loading ? (
          <div className="flex justify-center py-6">
            <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
          </div>
        ) : status ? (
          <div className="space-y-4">
            <div className="space-y-2 text-sm">
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">상태</span>
                <OTPStatusBadge otpEnabled={status.otp_enabled} otpVerified={status.otp_verified} />
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">설정 일시</span>
                <span>{formatDate(status.otp_created_at)}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">마지막 사용</span>
                <span>{formatDate(status.otp_last_used_at)}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">실패 횟수</span>
                <span>{status.otp_failed_attempts}</span>
              </div>
            </div>

            <div className="flex flex-wrap gap-2">
              {!status.otp_verified && !status.otp_enabled && (
                <Button size="sm" onClick={handleToggleEnabled} disabled={actionLoading}>
                  {actionLoading && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                  OTP 활성화
                </Button>
              )}
              {status.otp_verified && (
                <>
                  <Button size="sm" variant="outline" onClick={() => setConfirmAction('reset')} disabled={actionLoading}>
                    재발급
                  </Button>
                  <Button size="sm" variant="outline" onClick={handleToggleEnabled} disabled={actionLoading}>
                    {actionLoading && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                    {status.otp_enabled ? '비활성화' : '활성화'}
                  </Button>
                </>
              )}
              {(status.otp_verified || status.otp_enabled) && (
                <Button size="sm" variant="destructive" onClick={() => setConfirmAction('delete')} disabled={actionLoading}>
                  삭제
                </Button>
              )}
            </div>
          </div>
        ) : (
          <p className="py-4 text-center text-sm text-muted-foreground">OTP 상태를 불러올 수 없습니다.</p>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={onClose}>닫기</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
