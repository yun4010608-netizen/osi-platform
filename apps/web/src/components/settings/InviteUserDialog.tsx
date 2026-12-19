import { useState } from 'react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '@/components/ui/select'
import { userApi } from '@/services/user-api'
import type { OsiRole } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface InviteUserDialogProps {
  open: boolean
  onClose: () => void
  onInvited: () => void
}

/** 사용자 초대 다이얼로그 */
export function InviteUserDialog({ open, onClose, onInvited }: InviteUserDialogProps) {
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const [role, setRole] = useState<OsiRole>('viewer')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  function resetForm() {
    setEmail('')
    setName('')
    setRole('viewer')
    setError(null)
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    if (!email.trim() || !name.trim()) return
    setSaving(true)
    setError(null)
    try {
      await userApi.invite({ email: email.trim(), name: name.trim(), role })
      resetForm()
      onInvited()
      onClose()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '사용자 초대에 실패했습니다.'))
    } finally {
      setSaving(false)
    }
  }

  function handleOpenChange(v: boolean) {
    if (!v) { resetForm(); onClose() }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>사용자 초대</DialogTitle>
          <DialogDescription>새 사용자를 초대합니다.</DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="invite-email">이메일</Label>
            <Input
              id="invite-email"
              type="email"
              value={email}
              onChange={e => setEmail(e.target.value)}
              placeholder="user@example.com"
              required
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="invite-name">이름</Label>
            <Input
              id="invite-name"
              value={name}
              onChange={e => setName(e.target.value)}
              placeholder="홍길동"
              required
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="invite-role">역할</Label>
            <Select value={role} onValueChange={v => setRole(v as OsiRole)}>
              <SelectTrigger id="invite-role">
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

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => handleOpenChange(false)} disabled={saving}>
              취소
            </Button>
            <Button type="submit" disabled={saving || !email.trim() || !name.trim()}>
              {saving ? '초대 중...' : '초대'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
