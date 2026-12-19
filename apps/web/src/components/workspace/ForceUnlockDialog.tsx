import { ConfirmDialog } from '@/components/osi/ConfirmDialog'
import { formatRelativeTime } from '@/lib/format'
import type { LockInfo } from '@/services/lock-api'

interface ForceUnlockDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  workspaceName: string
  lock: LockInfo | null
  busy: boolean
  onConfirm: () => void
}

/**
 * 강제 잠금 해제 확인. 잠금을 가진 Run 이 살아 있으면 두 Run 이 같은 State 를 바꿔 엇갈릴 수 있으므로,
 * 누가 언제부터 가졌는지 보여 주고 워크스페이스 이름을 입력해야 푼다.
 */
export function ForceUnlockDialog({ open, onOpenChange, workspaceName, lock, busy, onConfirm }: ForceUnlockDialogProps) {
  const holder = lock?.run_id ?? lock?.locked_by ?? '알 수 없는 작업'
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={onOpenChange}
      title="잠금을 강제로 풉니다"
      destructive
      busy={busy}
      confirmLabel="강제 해제"
      confirmText={workspaceName}
      onConfirm={onConfirm}
      description={
        <div className="flex flex-col gap-2">
          <p>
            <span className="font-mono text-foreground">{holder}</span> 이(가)
            {lock?.locked_at ? ` ${formatRelativeTime(lock.locked_at)}부터` : ''} 잠금을 갖고 있습니다
            {lock?.operation ? ` (${lock.operation})` : ''}.
          </p>
          <p>
            그 Run 이 아직 돌고 있으면 두 작업이 같은 State 를 바꿔 엇갈릴 수 있습니다. 실행 엔진이 비정상 종료해 잠금만
            남은 것이 확실할 때만 푸세요.
          </p>
        </div>
      }
    />
  )
}
