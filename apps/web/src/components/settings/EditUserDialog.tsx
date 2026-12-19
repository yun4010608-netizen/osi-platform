import { useState, useEffect } from 'react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import {
  Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '@/components/ui/select'
import { userApi } from '@/services/user-api'
import type { UserListItem, OsiRole } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface EditUserDialogProps {
  open: boolean
  onClose: () => void
  user: UserListItem | null
  onUpdated: () => void
}

/** 사용자 수정 다이얼로그 */
export function EditUserDialog({ open, onClose, user, onUpdated }: EditUserDialogProps) {
  const [role, setRole] = useState<OsiRole>('viewer')
  const [saving, setSaving] = useState(false)
  const [toggling, setToggling] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (user) setRole(user.role)
  }, [user])

  async function handleSaveRole() {
    if (!user) return
    setSaving(true)
    setError(null)
    try {
      await userApi.updateRole(user.username, role)
      onUpdated()
      onClose()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '역할 변경에 실패했습니다.'))
    } finally {
      setSaving(false)
    }
  }

  async function handleToggleActive() {
    if (!user) return
    setToggling(true)
    setError(null)
    try {
      if (user.is_active) {
        await userApi.deactivate(user.username)
      } else {
        await userApi.activate(user.username)
      }
      onUpdated()
      onClose()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '상태 변경에 실패했습니다.'))
    } finally {
      setToggling(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={v => { if (!v) onClose() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>사용자 수정</DialogTitle>
          <DialogDescription>{user?.username} ({user?.email})</DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="edit-role">역할</Label>
            <Select value={role} onValueChange={v => setRole(v as OsiRole)}>
              <SelectTrigger id="edit-role">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="administrator">Administrator</SelectItem>
                <SelectItem value="operator">Operator</SelectItem>
                <SelectItem value="viewer">Viewer</SelectItem>
              </SelectContent>
            </Select>
          </div>

          {error && <p className="text-sm text-destructive">{error}</p>}
        </div>

        <DialogFooter>
          <Button
            type="button"
            variant={user?.is_active ? 'destructive' : 'outline'}
            onClick={handleToggleActive}
            disabled={toggling}
          >
            {toggling ? '처리 중...' : user?.is_active ? '비활성화' : '활성화'}
          </Button>
          <Button type="button" variant="outline" onClick={onClose} disabled={saving}>
            취소
          </Button>
          <Button onClick={handleSaveRole} disabled={saving || role === user?.role}>
            {saving ? '저장 중...' : '역할 저장'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
