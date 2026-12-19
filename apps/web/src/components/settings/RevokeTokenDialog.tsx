import { useState } from 'react'
import { AlertTriangle } from 'lucide-react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import type { TokenListItem } from '@/types'

interface RevokeTokenDialogProps {
  open: boolean
  token: TokenListItem | null
  onClose: () => void
  onConfirm: (tokenId: string) => Promise<void>
}

/** 토큰 폐기 확인 다이얼로그 */
export function RevokeTokenDialog({ open, token, onClose, onConfirm }: RevokeTokenDialogProps) {
  const [revoking, setRevoking] = useState(false)

  function handleOpenChange(v: boolean) {
    if (!v) onClose()
  }

  async function handleRevoke() {
    if (!token) return
    setRevoking(true)
    try {
      await onConfirm(token.id)
    } finally {
      setRevoking(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>토큰 폐기</DialogTitle>
          <DialogDescription>이 작업은 되돌릴 수 없습니다.</DialogDescription>
        </DialogHeader>

        <div className="flex items-start gap-3 rounded-md border border-destructive/20 bg-destructive/5 p-4">
          <AlertTriangle className="mt-0.5 h-5 w-5 shrink-0 text-destructive" />
          <div className="space-y-1">
            <p className="text-sm font-medium">
              &quot;{token?.description}&quot; 토큰을 폐기하시겠습니까?
            </p>
            <p className="text-sm text-muted-foreground">
              폐기된 토큰은 즉시 비활성화되며, 이후 인증에 사용할 수 없습니다.
            </p>
          </div>
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => handleOpenChange(false)} disabled={revoking}>
            취소
          </Button>
          <Button variant="destructive" onClick={handleRevoke} disabled={revoking}>
            {revoking ? '폐기 중...' : '폐기'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
