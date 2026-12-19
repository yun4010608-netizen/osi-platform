import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { FolderOpen, Plus, Search } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useProjects } from '@/hooks/useProjects'

interface CreateWorkspaceButtonProps {
  /** 이미 정해진 프로젝트가 있으면 바로 그 프로젝트의 생성 화면으로 간다 */
  projectId?: string
}

/** 새 워크스페이스: 프로젝트가 여럿이면 먼저 고르게 한다. */
export function CreateWorkspaceButton({ projectId }: CreateWorkspaceButtonProps) {
  const { projects, loading } = useProjects()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')

  function handleClick() {
    if (projectId) {
      navigate(`/projects/${projectId}/workspaces/new`)
      return
    }
    if (projects.length === 1) {
      navigate(`/projects/${projects[0].id}/workspaces/new`)
      return
    }
    setSearch('')
    setOpen(true)
  }

  function handleSelect(pid: string) {
    setOpen(false)
    navigate(`/projects/${pid}/workspaces/new`)
  }

  const keyword = search.trim().toLowerCase()
  const filtered = keyword
    ? projects.filter(
        (p) => p.name.toLowerCase().includes(keyword) || (p.description ?? '').toLowerCase().includes(keyword),
      )
    : projects

  return (
    <>
      <Button onClick={handleClick} disabled={loading}>
        <Plus className="h-4 w-4" strokeWidth={2} />
        새 워크스페이스
      </Button>

      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>프로젝트 선택</DialogTitle>
            <DialogDescription>워크스페이스를 만들 프로젝트를 고르세요.</DialogDescription>
          </DialogHeader>

          {projects.length === 0 ? (
            <div className="flex flex-col items-center gap-3 py-6 text-center">
              <FolderOpen className="h-10 w-10 text-muted-foreground" />
              <p className="text-sm text-muted-foreground">프로젝트가 없습니다. 먼저 프로젝트를 만드세요.</p>
              <Button variant="outline" size="sm" asChild>
                <Link to="/projects">프로젝트 관리로 이동</Link>
              </Button>
            </div>
          ) : (
            <>
              {projects.length > 5 && (
                <div className="relative">
                  <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    placeholder="프로젝트 검색"
                    aria-label="프로젝트 검색"
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    className="pl-9"
                  />
                </div>
              )}
              <div className="max-h-[300px] space-y-1 overflow-y-auto">
                {filtered.map((p) => (
                  <button
                    key={p.id}
                    type="button"
                    onClick={() => handleSelect(p.id)}
                    className="flex w-full items-center gap-3 rounded-lg border p-3 text-left transition-colors hover:bg-muted"
                  >
                    <FolderOpen className="h-4 w-4 shrink-0 text-muted-foreground" />
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-sm font-medium">{p.name}</p>
                      {p.description && <p className="truncate text-xs text-muted-foreground">{p.description}</p>}
                    </div>
                    <span className="shrink-0 text-xs text-muted-foreground">워크스페이스 {p.workspace_count}</span>
                  </button>
                ))}
                {filtered.length === 0 && keyword && (
                  <p className="py-4 text-center text-sm text-muted-foreground">검색 결과가 없습니다.</p>
                )}
              </div>
            </>
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}
