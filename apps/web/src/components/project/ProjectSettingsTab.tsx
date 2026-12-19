import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ConfirmDialog } from '@/components/osi/ConfirmDialog'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useToast } from '@/hooks/use-toast'
import { projectApi } from '@/services/project-api'
import type { Project } from '@/types'
import { getApiErrorMessage, getApiErrorStatus } from '@/utils/api-error'

interface ProjectSettingsTabProps {
  project: Project
  /** 저장한 뒤 서버가 돌려준 프로젝트 */
  onSaved?: (project: Project) => void
}

function parseTags(text: string): string[] {
  return text.split(',').map((t) => t.trim()).filter(Boolean)
}

/** 프로젝트 설정: 이름 · 기본 AWS 역할 · 태그 (서버 ProjectUpdate 와 같은 필드), 삭제 */
export function ProjectSettingsTab({ project, onSaved }: ProjectSettingsTabProps) {
  const navigate = useNavigate()
  const { hasPermission } = useOsiAuth()
  const { toast } = useToast()
  const canEdit = hasPermission('project:update')
  const canDelete = hasPermission('project:delete')

  const [name, setName] = useState(project.name)
  const [roleArn, setRoleArn] = useState(project.default_role_arn ?? '')
  const [tags, setTags] = useState((project.tags ?? []).join(', '))
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState<string | null>(null)

  async function handleSave(e: FormEvent) {
    e.preventDefault()
    if (!name.trim()) return
    setSaving(true)
    setError(null)
    try {
      const { data } = await projectApi.update(project.id, {
        name: name.trim(),
        default_role_arn: roleArn.trim() || null,
        tags: parseTags(tags),
      })
      toast({ title: '프로젝트 설정을 저장했습니다.' })
      onSaved?.(data)
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '저장에 실패했습니다.'))
    } finally {
      setSaving(false)
    }
  }

  async function handleDelete() {
    setDeleting(true)
    setDeleteError(null)
    try {
      await projectApi.delete(project.id)
      navigate('/projects')
    } catch (err: unknown) {
      setDeleteError(
        getApiErrorStatus(err) === 409
          // 서버 문구는 영어("Cannot delete project: N workspace(s) still attached")라 화면 문구로 바꾼다
          ? '워크스페이스가 남아 있어 삭제할 수 없습니다. 먼저 워크스페이스를 옮기거나 지우세요.'
          : getApiErrorMessage(err, '삭제에 실패했습니다.'),
      )
      setConfirmOpen(false)
    } finally {
      setDeleting(false)
    }
  }

  if (!canEdit && !canDelete) {
    return (
      <p className="rounded-card border bg-card px-5 py-8 text-center text-sm text-muted-foreground">
        프로젝트 설정은 관리자만 바꿀 수 있습니다.
      </p>
    )
  }

  return (
    <div className="flex flex-col gap-5">
      {canEdit && (
        <section aria-labelledby="prj-settings-h" className="rounded-card border bg-card p-5">
          <h2 id="prj-settings-h" className="mb-4 text-base font-semibold">프로젝트 정보</h2>
          <form onSubmit={handleSave} className="flex flex-col gap-4">
            <div className="grid gap-4 md:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="proj-settings-name">프로젝트 이름</Label>
                <Input id="proj-settings-name" value={name} onChange={(e) => setName(e.target.value)} required />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="proj-settings-tags">태그</Label>
                <Input id="proj-settings-tags" value={tags} onChange={(e) => setTags(e.target.value)} placeholder="prod, platform" />
                <p className="text-xs text-muted-foreground">쉼표로 나눕니다</p>
              </div>
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="proj-settings-role">기본 AWS 역할 (ARN)</Label>
              <Input
                id="proj-settings-role"
                value={roleArn}
                onChange={(e) => setRoleArn(e.target.value)}
                placeholder="arn:aws:iam::123456789012:role/osi-deployer"
                className="font-mono"
              />
              <p className="text-xs text-muted-foreground">워크스페이스에 역할을 따로 정하지 않으면 이 역할을 OIDC 로 맡습니다</p>
            </div>
            {error && <p role="alert" className="text-sm text-danger">{error}</p>}
            <div className="flex justify-end">
              <Button type="submit" disabled={saving || !name.trim()}>
                {saving && <Loader2 className="h-4 w-4 animate-spin" />}
                {saving ? '저장 중...' : '변경 사항 저장'}
              </Button>
            </div>
          </form>
        </section>
      )}

      {canDelete && (
        <section aria-labelledby="prj-danger-h" className="rounded-card border border-danger-line bg-card p-5">
          <h2 id="prj-danger-h" className="mb-3 text-base font-semibold text-danger">위험 영역</h2>
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-inner border px-4 py-3.5">
            <div className="flex min-w-0 flex-col gap-0.5">
              <span className="text-sm font-medium">프로젝트 삭제</span>
              <span className="text-xs text-muted-foreground">
                워크스페이스가 하나라도 남아 있으면 지울 수 없습니다. 되돌릴 수 없습니다.
              </span>
            </div>
            <Button variant="destructive" onClick={() => { setDeleteError(null); setConfirmOpen(true) }} disabled={deleting}>
              프로젝트 삭제
            </Button>
          </div>
          {deleteError && <p role="alert" className="mt-3 text-sm text-danger">{deleteError}</p>}
        </section>
      )}

      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title="프로젝트 삭제"
        description={<><strong>{project.name}</strong> 프로젝트를 삭제합니다. 이 작업은 되돌릴 수 없습니다.</>}
        confirmLabel="삭제"
        destructive
        busy={deleting}
        onConfirm={handleDelete}
      />
    </div>
  )
}
