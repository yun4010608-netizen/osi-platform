import { useState } from 'react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { projectApi } from '@/services/project-api'
import { useOrganization } from '@/hooks/useOrganization'
import { getApiErrorMessage } from '@/utils/api-error'

interface CreateProjectDialogProps {
  open: boolean
  onClose: () => void
  onCreated: () => void
}

/** 프로젝트 생성 다이얼로그 */
export function CreateProjectDialog({ open, onClose, onCreated }: CreateProjectDialogProps) {
  const { org, loading: orgLoading } = useOrganization()
  const [name, setName] = useState('')
  const [roleArn, setRoleArn] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  function resetForm() {
    setName('')
    setRoleArn('')
    setError(null)
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    if (!name.trim() || !org?.id) {
      if (!org?.id) setError('조직 정보를 불러올 수 없습니다.')
      return
    }
    setSaving(true)
    setError(null)
    try {
      await projectApi.create({
        name: name.trim(),
        organization_id: org.id,
        ...(roleArn.trim() ? { default_role_arn: roleArn.trim() } : {}),
      })
      resetForm()
      onCreated()
      onClose()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '프로젝트 생성에 실패했습니다.'))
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
          <DialogTitle>프로젝트 생성</DialogTitle>
          <DialogDescription>새 프로젝트를 생성합니다.</DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="proj-name">프로젝트 이름</Label>
            <Input
              id="proj-name"
              value={name}
              onChange={e => setName(e.target.value)}
              placeholder="프로젝트 이름을 입력하세요"
              required
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="proj-role">기본 AWS 역할 (ARN, 선택)</Label>
            <Input
              id="proj-role"
              value={roleArn}
              onChange={e => setRoleArn(e.target.value)}
              placeholder="arn:aws:iam::123456789012:role/osi-deployer"
              className="font-mono"
            />
            <p className="text-xs text-muted-foreground">워크스페이스에 역할을 따로 정하지 않으면 이 역할을 OIDC 로 맡습니다</p>
          </div>

          {error && <p role="alert" className="text-sm text-danger">{error}</p>}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => handleOpenChange(false)} disabled={saving}>
              취소
            </Button>
            <Button type="submit" disabled={saving || !name.trim() || orgLoading || !org?.id}>
              {saving ? '생성 중...' : '생성'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
