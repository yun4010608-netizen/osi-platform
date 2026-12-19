import { Link, useParams, useSearchParams } from 'react-router-dom'
import { AlertCircle } from 'lucide-react'
import { Skeleton } from '@/components/ui/skeleton'
import { useProject, useProjects } from '@/hooks/useProjects'
import { useSetBreadcrumbs } from '@/contexts/BreadcrumbContext'
import { ProjectWorkspacesTab } from '@/components/project/ProjectWorkspacesTab'
import { ProjectTeamsTab } from '@/components/project/ProjectTeamsTab'
import { ProjectVariablesTab } from '@/components/project/ProjectVariablesTab'
import { ProjectSettingsTab } from '@/components/project/ProjectSettingsTab'
import { ProjectPoliciesTab } from '@/components/project/ProjectPoliciesTab'
import { SectionTabs } from '@/components/osi/SectionTabs'
import { CreateWorkspaceButton } from '@/components/workspace/CreateWorkspaceButton'
import { cn } from '@/lib/utils'
import type { Project, ProjectTab } from '@/types'

const PROJECT_TABS: { key: ProjectTab; label: string; count?: (p: Project) => number }[] = [
  { key: 'workspaces', label: '워크스페이스', count: (p) => p.workspace_count },
  { key: 'teams', label: '팀 접근', count: (p) => p.team_count },
  { key: 'variables', label: '변수' },
  { key: 'policies', label: '정책' },
  { key: 'settings', label: '설정' },
]
const VALID_TABS: ProjectTab[] = PROJECT_TABS.map((t) => t.key)

/** 프로젝트 상세: 왼쪽 프로젝트 목록 · 머리(이름 · 설명 · 워크스페이스 추가) · 밑줄 탭 */
export default function ProjectDetailPage() {
  const { id } = useParams<{ id: string }>()
  const [searchParams] = useSearchParams()
  const { project, loading, error, setProject } = useProject(id)
  const { projects } = useProjects()
  useSetBreadcrumbs(project ? [{ label: '프로젝트', to: '/projects' }, { label: project.name }] : null)

  const tabParam = searchParams.get('tab') as ProjectTab | null
  const currentTab: ProjectTab = tabParam && VALID_TABS.includes(tabParam) ? tabParam : 'workspaces'

  return (
    <div className="flex flex-wrap items-start gap-6">
      <nav aria-label="프로젝트 목록" className="flex flex-[0_0_220px] flex-col gap-2">
        <div className="flex items-center justify-between px-2">
          <h2 className="text-[13px] font-semibold text-muted-foreground">
            프로젝트 <span className="font-mono font-normal">{projects.length}</span>
          </h2>
          <Link to="/projects" className="text-xs text-[#1E47C2] hover:text-foreground dark:text-info">전체 보기</Link>
        </div>
        <ul className="flex flex-col gap-0.5">
          {projects.map((p) => (
            <li key={p.id}>
              <Link
                to={`/projects/${p.id}?tab=${currentTab}`}
                aria-current={p.id === id ? 'page' : undefined}
                className={cn(
                  'flex flex-col rounded-lg px-3 py-2 text-foreground',
                  p.id === id ? 'bg-card shadow-sm ring-1 ring-border' : 'hover:bg-muted',
                )}
              >
                <span className={cn('truncate text-sm', p.id === id ? 'font-semibold' : 'font-medium')}>{p.name}</span>
                <span className="text-xs text-muted-foreground">워크스페이스 {p.workspace_count} · 팀 {p.team_count}</span>
              </Link>
            </li>
          ))}
        </ul>
      </nav>

      <div className="flex min-w-0 flex-[1_1_600px] flex-col gap-6">
        {loading ? (
          <div className="space-y-3">
            <Skeleton className="h-8 w-64" />
            <Skeleton className="h-4 w-96" />
            <Skeleton className="h-48 w-full" />
          </div>
        ) : error || !project ? (
          <div className="flex flex-col items-center justify-center gap-2 p-12 text-muted-foreground">
            <AlertCircle className="h-8 w-8" />
            <p className="text-sm">{error || '프로젝트를 찾을 수 없습니다.'}</p>
          </div>
        ) : (
          <>
            <div className="flex flex-col gap-4">
              <div className="flex flex-wrap items-end justify-between gap-4">
                <div className="flex min-w-0 flex-col gap-1">
                  <h1 className="text-[26px] font-semibold leading-tight tracking-[-0.02em]">{project.name}</h1>
                  {project.description && <p className="text-muted-foreground">{project.description}</p>}
                </div>
                <CreateWorkspaceButton projectId={project.id} />
              </div>
              <SectionTabs
                label="프로젝트 탭"
                current={currentTab}
                tabs={PROJECT_TABS.map((tab) => ({
                  key: tab.key,
                  label: tab.count ? `${tab.label} ${tab.count(project)}` : tab.label,
                  to: `/projects/${project.id}?tab=${tab.key}`,
                }))}
              />
            </div>

            {currentTab === 'workspaces' && <ProjectWorkspacesTab projectId={project.id} />}
            {currentTab === 'teams' && <ProjectTeamsTab projectId={project.id} />}
            {currentTab === 'variables' && <ProjectVariablesTab projectId={project.id} />}
            {currentTab === 'policies' && <ProjectPoliciesTab projectId={project.id} />}
            {currentTab === 'settings' && <ProjectSettingsTab project={project} onSaved={setProject} />}
          </>
        )}
      </div>
    </div>
  )
}
