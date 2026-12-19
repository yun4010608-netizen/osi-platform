import { Loader2 } from 'lucide-react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { useCreateRun } from '@/hooks/useCreateRun'

interface NewRunDialogProps {
  workspaceId: string
  workspaceName: string
  open: boolean
  onOpenChange: (open: boolean) => void
  onRunCreated?: () => void
}

/**
 * 새 Run: 언제나 Plan 부터 시작한다. 적용(Apply)은 Plan · 정책 검사 뒤 승인으로만 시작한다
 * (서버도 Plan 없이 들어온 apply 를 받지 않는다). 자동 적용은 워크스페이스 설정이 정한다.
 */
export function NewRunDialog({ workspaceId, workspaceName, open, onOpenChange, onRunCreated }: NewRunDialogProps) {
  const { createRun, loading } = useCreateRun()

  const handleConfirm = async () => {
    const result = await createRun(workspaceId, 'plan')
    if (result) {
      onOpenChange(false)
      onRunCreated?.()
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Plan 실행 — {workspaceName}</DialogTitle>
          <DialogDescription>
            지금 코드로 Plan 을 만듭니다. 바뀌는 리소스와 정책 검사 결과를 본 뒤 승인하면 그 Plan 그대로 적용합니다.
            워크스페이스가 자동 적용으로 설정돼 있으면 승인 없이 적용합니다.
          </DialogDescription>
        </DialogHeader>

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={loading}>
            취소
          </Button>
          <Button onClick={handleConfirm} disabled={loading}>
            {loading && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            {loading ? '시작하는 중...' : 'Plan 실행'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
