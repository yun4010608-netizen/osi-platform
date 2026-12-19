import { useEffect, useState } from 'react'
import { X } from 'lucide-react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Badge } from '@/components/ui/badge'
import {
  Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '@/components/ui/select'
import { workspaceApi } from '@/services/workspace-api'
import { projectApi } from '@/services/project-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type {
  TokenListItem, TokenUpdateRequest, TokenScopeType, Workspace, Project,
} from '@/types'

interface EditTokenDialogProps {
  open: boolean
  token: TokenListItem | null
  onClose: () => void
  onSave: (tokenId: string, req: TokenUpdateRequest) => Promise<void>
}

/** 발급된 토큰의 설명/스코프/허용 리소스를 수정하는 다이얼로그 */
export function EditTokenDialog({ open, token, onClose, onSave }: EditTokenDialogProps) {
  const [description, setDescription] = useState('')
  const [scopeType, setScopeType] = useState<TokenScopeType>('organization')
  const [selectedWorkspaces, setSelectedWorkspaces] = useState<string[]>([])
  const [selectedProject, setSelectedProject] = useState('')
  const [workspaces, setWorkspaces] = useState<Workspace[]>([])
  const [wsNames, setWsNames] = useState<Record<string, string>>({})
  const [projects, setProjects] = useState<Project[]>([])
  const [workspaceSearch, setWorkspaceSearch] = useState('')
  const [workspacesLoading, setWorkspacesLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  // 다이얼로그가 열릴 때 기존 토큰 값으로 초기화
  useEffect(() => {
    if (!open || !token) return
    setDescription(token.description)
    setScopeType(token.scope_type)
    setSelectedWorkspaces(token.scope_type === 'workspace' ? [...token.scope_resources] : [])
    setSelectedProject(token.scope_type === 'project' ? (token.scope_resources[0] ?? '') : '')
    setWorkspaceSearch('')
    setError(null)
  }, [open, token])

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
        const list = data.workspaces ?? []
        setWorkspaces(list)
        // 검색 결과에서 ID → 이름 매핑을 누적해 선택 항목 표시에 사용
        setWsNames(prev => {
          const next = { ...prev }
          list.forEach(ws => { next[ws.id] = ws.name })
          return next
        })
      }).catch(() => setWorkspaces([]))
        .finally(() => setWorkspacesLoading(false))
    }, 300)
    return () => clearTimeout(timer)
  }, [open, scopeType, workspaceSearch])

  function handleOpenChange(v: boolean) {
    if (!v) { setError(null); onClose() }
  }

  function toggleWorkspace(id: string) {
    setSelectedWorkspaces(prev =>
      prev.includes(id) ? prev.filter(w => w !== id) : [...prev, id]
    )
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    if (!token) return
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

    const req: TokenUpdateRequest = {
      description: description.trim(),
      scope_type: scopeType,
      scope_resources: scopeType === 'workspace'
        ? selectedWorkspaces
        : scopeType === 'project'
          ? [selectedProject]
          : [],
    }

    try {
      await onSave(token.id, req)
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '토큰 수정에 실패했습니다.'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>API 토큰 수정</DialogTitle>
          <DialogDescription>
            스코프와 허용 리소스를 변경합니다. 토큰 문자열은 그대로 유지되며,
            변경 내용은 다음 API 호출부터 적용됩니다.
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="edit-token-desc">설명</Label>
            <Input
              id="edit-token-desc"
              value={description}
              onChange={e => setDescription(e.target.value)}
              placeholder="토큰 용도를 입력하세요"
              maxLength={255}
              required
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="edit-token-scope">스코프</Label>
            <Select value={scopeType} onValueChange={v => setScopeType(v as TokenScopeType)}>
              <SelectTrigger id="edit-token-scope">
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
                <Label>허용 Workspace</Label>
                {selectedWorkspaces.length > 0 && (
                  <span className="text-xs text-muted-foreground">
                    {selectedWorkspaces.length}개 선택됨
                  </span>
                )}
              </div>

              {selectedWorkspaces.length > 0 && (
                <div className="flex flex-wrap gap-1.5">
                  {selectedWorkspaces.map(id => (
                    <Badge key={id} variant="secondary" className="gap-1">
                      {wsNames[id] ?? id}
                      <button
                        type="button"
                        aria-label={`${wsNames[id] ?? id} 제거`}
                        onClick={() => toggleWorkspace(id)}
                        className="rounded-sm hover:text-destructive"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </Badge>
                  ))}
                </div>
              )}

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
              {saving ? '저장 중...' : '저장'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
