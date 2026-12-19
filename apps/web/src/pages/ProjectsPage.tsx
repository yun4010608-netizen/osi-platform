import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Plus, AlertCircle } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { PageHeader } from '@/components/osi/PageHeader'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useProjects } from '@/hooks/useProjects'
import { useTeamManagementAccess } from '@/hooks/useTeamManagementAccess'
import { CreateProjectDialog } from '@/components/project/CreateProjectDialog'
import { cn } from '@/lib/utils'

/** 프로젝트 목록: 팀 접근과 정책을 나누는 단위 */
export default function ProjectsPage() {
  const { hasPermission } = useOsiAuth()
  // team admin 은 전역 역할과 무관하게 프로젝트를 생성할 수 있다 (Req 13.5).
  const { isTeamAdmin } = useTeamManagementAccess()
  const canCreateProject = hasPermission('project:create') || isTeamAdmin
  const { projects, loading, error, refetch } = useProjects()
  const [createOpen, setCreateOpen] = useState(false)

  if (error) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 p-12 text-muted-foreground">
        <AlertCircle className="h-8 w-8" />
        <p className="text-sm">{error}</p>
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title="프로젝트"
        description={`${loading ? '…' : `${projects.length}개`} 프로젝트 · 팀 접근과 정책은 프로젝트 단위로 나눕니다`}
        actions={
          canCreateProject && (
            <Button onClick={() => setCreateOpen(true)}>
              <Plus className="h-4 w-4" strokeWidth={2} />
              새 프로젝트
            </Button>
          )
        }
      />

      {loading ? (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(min(300px,100%),1fr))] gap-4">
          {Array.from({ length: 3 }).map((_, i) => (
            <Skeleton key={i} className="h-32 w-full" />
          ))}
        </div>
      ) : projects.length === 0 ? (
        <div className="rounded-card border bg-card px-5 py-12 text-center text-sm text-muted-foreground">프로젝트가 없습니다.</div>
      ) : (
        <ul aria-label="프로젝트 목록" className="grid grid-cols-[repeat(auto-fill,minmax(min(300px,100%),1fr))] gap-4">
          {projects.map((project) => (
            <li key={project.id}>
              <Link
                to={`/projects/${project.id}`}
                className="flex h-full flex-col gap-2 rounded-card border bg-card p-5 text-foreground transition-colors hover:border-foreground/40"
              >
                <span className="text-[15px] font-semibold">{project.name}</span>
                <span className={cn('truncate text-xs text-muted-foreground', project.default_role_arn && 'font-mono')}>
                  {project.default_role_arn ? project.default_role_arn.replace(/^arn:aws:iam::\d+:/, '') : '기본 AWS 역할 없음'}
                </span>
                <span className="mt-auto flex flex-wrap items-center gap-x-3 gap-y-1.5 text-xs text-ink-2 dark:text-muted-foreground">
                  <span>워크스페이스 {project.workspace_count}</span>
                  <span>팀 {project.team_count}</span>
                  {project.tags?.map((tag) => (
                    <span key={tag} className="rounded-badge bg-secondary px-1.5 py-0.5">{tag}</span>
                  ))}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}

      <CreateProjectDialog open={createOpen} onClose={() => setCreateOpen(false)} onCreated={refetch} />
    </div>
  )
}
