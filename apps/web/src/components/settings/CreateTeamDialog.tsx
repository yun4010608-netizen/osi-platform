import { useState } from 'react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { teamApi } from '@/services/team-api'
import { getApiErrorMessage } from '@/utils/api-error'

interface CreateTeamDialogProps {
  open: boolean
  onClose: () => void
  onCreated: () => void
}

/** 팀 생성 다이얼로그 */
export function CreateTeamDialog({ open, onClose, onCreated }: CreateTeamDialogProps) {
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  function resetForm() {
    setName('')
    setDescription('')
    setError(null)
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    if (!name.trim()) return
    setSaving(true)
    setError(null)
    try {
      await teamApi.create({ name: name.trim(), description })
      resetForm()
      onCreated()
      onClose()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '팀 생성에 실패했습니다.'))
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
          <DialogTitle>팀 생성</DialogTitle>
          <DialogDescription>새 팀을 생성합니다.</DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="team-name">팀 이름</Label>
            <Input
              id="team-name"
              value={name}
              onChange={e => setName(e.target.value)}
              placeholder="팀 이름을 입력하세요"
              required
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="team-desc">설명</Label>
            <Textarea
              id="team-desc"
              value={description}
              onChange={e => setDescription(e.target.value)}
              placeholder="팀 설명을 입력하세요"
              rows={3}
            />
          </div>

          {error && <p className="text-sm text-destructive">{error}</p>}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => handleOpenChange(false)} disabled={saving}>
              취소
            </Button>
            <Button type="submit" disabled={saving || !name.trim()}>
              {saving ? '생성 중...' : '생성'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
