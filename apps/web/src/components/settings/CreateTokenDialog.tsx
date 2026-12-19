import { useEffect, useState } from 'react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '@/components/ui/select'
import { workspaceApi } from '@/services/workspace-api'
import { projectApi } from '@/services/project-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type { TokenCreateRequest, TokenScopeType, Workspace, Project } from '@/types'

interface CreateTokenDialogProps {
  open: boolean
  onClose: () => void
  onCreated: (req: TokenCreateRequest) => Promise<void>
}

/** 토큰 생성 다이얼로그 */
export function CreateTokenDialog({ open, onClose, onCreated }: CreateTokenDialogProps) {
  const [description, setDescription] = useState('')
  const [expiresIn, setExpiresIn] = useState('90')
  const [scopeType, setScopeType] = useState<TokenScopeType>('organization')
  const [selectedWorkspaces, setSelectedWorkspaces] = useState<string[]>([])
  const [selectedProject, setSelectedProject] = useState('')
  const [workspaces, setWorkspaces] = useState<Workspace[]>([])
  const [projects, setProjects] = useState<Project[]>([])
  const [workspaceSearch, setWorkspaceSearch] = useState('')
  const [workspacesLoading, setWorkspacesLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (open && scopeType === 'project') {
      projectApi.list().then(res => {
        const items = res.data?.items ?? (Array.isArray(res.data) ? res.data : [])
        setProjects(items)
      }).catch(() => setProjects([]))
    }
  }, [open, scopeType])

  useEffect(() => {
    if (!open || scopeType !== 'workspace') return
    const query = workspaceSearch.trim()
    setWorkspacesLoading(true)
    const timer = setTimeout(() => {
      workspaceApi.list({ name: query || undefined, limit: 100 }).then(({ data }) => {
        setWorkspaces(data.workspaces ?? [])
      }).catch(() => setWorkspaces([]))
        .finally(() => setWorkspacesLoading(false))
    }, 300)
    return () => clearTimeout(timer)
  }, [open, scopeType, workspaceSearch])

  function resetForm() {
    setDescription('')
    setExpiresIn('90')
    setScopeType('organization')
    setSelectedWorkspaces([])
    setSelectedProject('')
    setWorkspaceSearch('')
    setError(null)
  }

  function handleOpenChange(v: boolean) {
    if (!v) { resetForm(); onClose() }
  }

  function toggleWorkspace(id: string) {
    setSelectedWorkspaces(prev =>
      prev.includes(id) ? prev.filter(w => w !== id) : [...prev, id]
    )
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    if (!description.trim()) return
    if (scopeType === 'workspace' && selectedWorkspaces.length === 0) {
      setError('Workspace를 하나 이상 선택해주세요.')
      return
    }
    if (scopeType === 'project' && !selectedProject) {
      setError('Project를 선택해주세요.')
      return
    }

    setSaving(true)
    setError(null)

    const expiresAt = new Date()
    const value = Number(expiresIn)
    if (value < 1) {
      expiresAt.setTime(expiresAt.getTime() + 60 * 60 * 1000)
    } else {
      expiresAt.setDate(expiresAt.getDate() + value)
    }

    const req: TokenCreateRequest = {
      description: description.trim(),
      expires_at: expiresAt.toISOString(),
      scope_type: scopeType,
      scope_resources: scopeType === 'workspace'
        ? selectedWorkspaces
        : scopeType === 'project'
          ? [selectedProject]
          : [],
    }

    try {
      await onCreated(req)
      resetForm()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '토큰 생성에 실패했습니다.'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>API 토큰 생성</DialogTitle>
          <DialogDescription>새 API 토큰을 생성합니다.</DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="token-desc">설명</Label>
            <Input
              id="token-desc"
              value={description}
              onChange={e => setDescription(e.target.value)}
              placeholder="토큰 용도를 입력하세요"
              maxLength={255}
              required
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="token-expiry">만료 기간</Label>
            <Select value={expiresIn} onValueChange={setExpiresIn}>
              <SelectTrigger id="token-expiry">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="0.0416">1시간</SelectItem>
                <SelectItem value="1">1일</SelectItem>
                <SelectItem value="7">7일</SelectItem>
                <SelectItem value="30">30일</SelectItem>
                <SelectItem value="90">90일 (기본)</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-2">
            <Label htmlFor="token-scope">스코프</Label>
            <Select value={scopeType} onValueChange={v => setScopeType(v as TokenScopeType)}>
              <SelectTrigger id="token-scope">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="organization">Organization (전체)</SelectItem>
                <SelectItem value="project">Project</SelectItem>
                <SelectItem value="workspace">Workspace</SelectItem>
              </SelectContent>
            </Select>
          </div>

          {scopeType === 'project' && (
            <div className="space-y-2">
              <Label>Project 선택</Label>
              <Select value={selectedProject} onValueChange={setSelectedProject}>
                <SelectTrigger><SelectValue placeholder="Project를 선택하세요" /></SelectTrigger>
                <SelectContent>
                  {projects.map(p => (
                    <SelectItem key={p.id} value={p.name}>{p.name}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}

          {scopeType === 'workspace' && (
            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <Label>Workspace 선택</Label>
                {selectedWorkspaces.length > 0 && (
                  <span className="text-xs text-muted-foreground">
                    {selectedWorkspaces.length}개 선택됨
                  </span>
                )}
              </div>
              <Input
                value={workspaceSearch}
                onChange={e => setWorkspaceSearch(e.target.value)}
                placeholder="Workspace 이름 검색"
              />
              <div className="max-h-40 overflow-y-auto rounded-md border p-2 space-y-1">
                {workspacesLoading ? (
                  <p className="text-xs text-muted-foreground py-2 text-center">
                    불러오는 중...
                  </p>
                ) : workspaces.length === 0 ? (
                  <p className="text-xs text-muted-foreground py-2 text-center">
                    {workspaceSearch.trim() ? '검색 결과가 없습니다.' : 'Workspace가 없습니다.'}
                  </p>
                ) : (
                  workspaces.map(ws => (
                    <label
                      key={ws.id}
                      className="flex items-center gap-2 rounded px-2 py-1.5 text-sm hover:bg-accent cursor-pointer"
                    >
                      <input
                        type="checkbox"
                        checked={selectedWorkspaces.includes(ws.id)}
                        onChange={() => toggleWorkspace(ws.id)}
                        className="rounded"
                      />
                      {ws.name}
                    </label>
                  ))
                )}
              </div>
            </div>
          )}

          {error && <p className="text-sm text-destructive">{error}</p>}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => handleOpenChange(false)} disabled={saving}>
              취소
            </Button>
            <Button type="submit" disabled={saving || !description.trim()}>
              {saving ? '생성 중...' : '생성'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
