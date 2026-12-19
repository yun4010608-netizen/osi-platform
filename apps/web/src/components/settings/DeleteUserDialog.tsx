import { useState, useEffect } from 'react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Input } from '@/components/ui/input'
import { userApi } from '@/services/user-api'
import type { UserListItem } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface DeleteUserDialogProps {
  open: boolean
  onClose: () => void
  user: UserListItem | null
  onDeleted: () => void
}

/** 사용자 영구 삭제 다이얼로그 (되돌릴 수 없는 파괴적 작업 → 사용자명 입력 확인) */
export function DeleteUserDialog({ open, onClose, user, onDeleted }: DeleteUserDialogProps) {
  const [confirmText, setConfirmText] = useState('')
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (open) {
      setConfirmText('')
      setError(null)
    }
  }, [open])

  async function handleDelete() {
    if (!user) return
    setDeleting(true)
    setError(null)
    try {
      await userApi.remove(user.username)
      onDeleted()
      onClose()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '사용자 삭제에 실패했습니다.'))
    } finally {
      setDeleting(false)
    }
  }

  const canDelete = !!user && confirmText === user.username

  return (
    <Dialog open={open} onOpenChange={v => { if (!v) onClose() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>사용자 삭제</DialogTitle>
          <DialogDescription>
            이 작업은 되돌릴 수 없습니다. {user?.username} ({user?.email}) 계정과
            팀 멤버십, 개별 권한, API 토큰이 모두 삭제됩니다.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="confirm-username">
              확인을 위해 사용자명 <span className="font-mono font-semibold">{user?.username}</span> 을(를) 입력하세요
            </Label>
            <Input
              id="confirm-username"
              value={confirmText}
              onChange={e => setConfirmText(e.target.value)}
              autoComplete="off"
              placeholder={user?.username}
            />
          </div>

          {error && <p className="text-sm text-destructive">{error}</p>}
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose} disabled={deleting}>
            취소
          </Button>
          <Button type="button" variant="destructive" onClick={handleDelete} disabled={!canDelete || deleting}>
            {deleting ? '삭제 중...' : '영구 삭제'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
