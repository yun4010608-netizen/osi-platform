import { useEffect, useState } from 'react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Switch } from '@/components/ui/switch'
import {
  Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '@/components/ui/select'
import type { Variable } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface VariableFormProps {
  open: boolean
  onClose: () => void
  workspaceId: string
  variable?: Variable
  onSave?: (data: { key: string; value: string; category: 'terraform' | 'env'; sensitive: boolean; hcl: boolean }) => Promise<void>
}

/** 변수 추가/수정 다이얼로그 */
export function VariableForm({ open, onClose, workspaceId: _workspaceId, variable, onSave }: VariableFormProps) {
  const isEdit = !!variable
  const [key, setKey] = useState(variable?.key ?? '')
  const [value, setValue] = useState(variable?.value ?? '')
  const [category, setCategory] = useState<'terraform' | 'env'>(variable?.category ?? 'terraform')
  const [sensitive, setSensitive] = useState(variable?.sensitive ?? false)
  const [hcl, setHcl] = useState(variable?.hcl ?? false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  // variable prop이 바뀌거나 모달이 열릴 때 폼 상태 동기화
  useEffect(() => {
    if (open) {
      setKey(variable?.key ?? '')
      setValue(variable?.value ?? '')
      setCategory(variable?.category ?? 'terraform')
      setSensitive(variable?.sensitive ?? false)
      setHcl(variable?.hcl ?? false)
      setError(null)
    }
  }, [open, variable])

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    if (!key.trim()) return

    setSaving(true)
    setError(null)
    try {
      const payload = { key: key.trim(), value, category, sensitive, hcl }
      if (onSave) {
        await onSave(payload)
      }
      onClose()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '변수를 저장할 수 없습니다.'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={v => !v && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{isEdit ? '변수 수정' : '변수 추가'}</DialogTitle>
          <DialogDescription>
            {isEdit ? '변수 값을 수정합니다.' : '새 변수를 추가합니다.'}
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="var-key">키</Label>
            <Input
              id="var-key"
              value={key}
              onChange={e => setKey(e.target.value)}
              placeholder="VARIABLE_NAME"
              required
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="var-value">값</Label>
            <Textarea
              id="var-value"
              value={value}
              onChange={e => setValue(e.target.value)}
              placeholder="변수 값을 입력하세요"
              rows={3}
            />
          </div>

          <div className="space-y-2">
            <Label>카테고리</Label>
            <Select value={category} onValueChange={v => setCategory(v as 'terraform' | 'env')}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="terraform">Terraform</SelectItem>
                <SelectItem value="env">환경 변수</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="flex items-center justify-between">
            <Label htmlFor="var-sensitive">민감한 값</Label>
            <Switch id="var-sensitive" checked={sensitive} onCheckedChange={setSensitive} />
          </div>

          <div className="flex items-center justify-between">
            <Label htmlFor="var-hcl">HCL</Label>
            <Switch id="var-hcl" checked={hcl} onCheckedChange={setHcl} />
          </div>

          {error && <p className="text-sm text-destructive">{error}</p>}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose} disabled={saving}>
              취소
            </Button>
            <Button type="submit" disabled={saving || !key.trim()}>
              {saving ? '저장 중...' : '저장'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
