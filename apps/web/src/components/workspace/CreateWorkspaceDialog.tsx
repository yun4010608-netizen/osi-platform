import { useState } from 'react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { workspaceApi } from '@/services/workspace-api'
import { useOrganization } from '@/hooks/useOrganization'
import { getApiErrorMessage } from '@/utils/api-error'

interface CreateWorkspaceDialogProps {
  open: boolean
  onClose: () => void
  onCreated: () => void
  projectId: string
}

/** 워크스페이스 생성 다이얼로그 */
export function CreateWorkspaceDialog({ open, onClose, onCreated, projectId }: CreateWorkspaceDialogProps) {
  const { org } = useOrganization()
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [vcsRepoUrl, setVcsRepoUrl] = useState('')
  const [branch, setBranch] = useState('')
  const [workingDirectory, setWorkingDirectory] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  function resetForm() {
    setName('')
    setDescription('')
    setVcsRepoUrl('')
    setBranch('')
    setWorkingDirectory('')
    setError(null)
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    if (!name.trim()) return

    setSaving(true)
    setError(null)
    try {
      await workspaceApi.create({
        name: name.trim(),
        description,
        project_id: projectId,
        organization_id: org?.id,
        vcs_repo_url: vcsRepoUrl || undefined,
        vcs_branch: branch || undefined,
        working_directory: workingDirectory || undefined,
      })
      resetForm()
      onCreated()
      onClose()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '워크스페이스를 생성할 수 없습니다.'))
    } finally {
      setSaving(false)
    }
  }

  function handleOpenChange(v: boolean) {
    if (!v) {
      resetForm()
      onClose()
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>워크스페이스 생성</DialogTitle>
          <DialogDescription>새 워크스페이스를 생성합니다.</DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="cw-name">이름</Label>
            <Input
              id="cw-name"
              value={name}
              onChange={e => setName(e.target.value)}
              placeholder="my-workspace"
              required
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="cw-desc">설명</Label>
            <Textarea
              id="cw-desc"
              value={description}
              onChange={e => setDescription(e.target.value)}
              placeholder="워크스페이스 설명을 입력하세요"
              rows={3}
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="cw-vcs">VCS 저장소 URL</Label>
            <Input
              id="cw-vcs"
              value={vcsRepoUrl}
              onChange={e => setVcsRepoUrl(e.target.value)}
              placeholder="https://github.com/org/repo"
            />
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-2">
              <Label htmlFor="cw-branch">브랜치</Label>
              <Input
                id="cw-branch"
                value={branch}
                onChange={e => setBranch(e.target.value)}
                placeholder="main"
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="cw-dir">작업 디렉토리</Label>
              <Input
                id="cw-dir"
                value={workingDirectory}
                onChange={e => setWorkingDirectory(e.target.value)}
                placeholder="/"
              />
            </div>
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
