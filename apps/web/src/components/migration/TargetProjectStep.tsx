import { useEffect } from 'react'
import { Button } from '@/components/ui/button'
import { MigrationStep } from './MigrationStep'
import type { Project, VCSProvider } from '@/types'

interface TargetProjectStepProps {
  tfcProjectName: string
  selectedWorkspaceCount: number
  platformProjects: Project[]
  targetProjectId: string
  onSelect: (projectId: string) => void
  vcsProviders?: VCSProvider[]
  vcsProviderId?: string
  onVcsProviderSelect?: (providerId: string) => void
  onStart: () => void
  loading?: boolean
}

export function TargetProjectStep({
  tfcProjectName,
  selectedWorkspaceCount,
  platformProjects,
  targetProjectId,
  onSelect,
  vcsProviders = [],
  vcsProviderId = '',
  onVcsProviderSelect = () => {},
  onStart,
  loading,
}: TargetProjectStepProps) {
  // Auto-match: pre-select platform project with same name as TFC project
  useEffect(() => {
    if (targetProjectId) return
    const match = platformProjects.find(p => p.name === tfcProjectName)
    if (match) {
      onSelect(match.id)
    }
  }, [platformProjects, tfcProjectName, targetProjectId, onSelect])

  const selectedProject = platformProjects.find(p => p.id === targetProjectId)

  return (
    <MigrationStep title="대상 프로젝트" description="옮겨 갈 프로젝트와, 코드 저장소를 연결할 VCS 프로바이더를 고르세요.">
      <div className="space-y-4">
        {platformProjects.length === 0 ? (
          <div className="rounded-md bg-muted p-4 text-sm space-y-2">
            <p>프로젝트가 없습니다. 먼저 프로젝트를 생성해주세요.</p>
            <a href="/projects" className="text-primary underline text-sm">
              프로젝트 생성 페이지로 이동
            </a>
          </div>
        ) : (
          <div className="space-y-2">
            {platformProjects.map(project => (
              <button
                key={project.id}
                type="button"
                data-testid={`target-project-${project.id}`}
                className={`w-full text-left rounded-md border p-3 cursor-pointer hover:bg-muted/50 ${
                  targetProjectId === project.id ? 'border-primary bg-muted' : ''
                }`}
                onClick={() => onSelect(project.id)}
              >
                <span className="font-medium text-sm">{project.name}</span>
                {project.description && (
                  <p className="text-xs text-muted-foreground mt-1">{project.description}</p>
                )}
              </button>
            ))}
          </div>
        )}

        {/* VCS Provider 선택 */}
        <div className="space-y-2">
          <label className="text-sm font-medium" htmlFor="vcs-provider-select">
            VCS Provider (선택)
          </label>
          <p className="text-xs text-muted-foreground">
            마이그레이션할 워크스페이스에 연결할 VCS Provider를 선택하세요.
          </p>
          <select
            id="vcs-provider-select"
            data-testid="vcs-provider-select"
            className="w-full rounded-md border bg-background px-3 py-2 text-sm"
            value={vcsProviderId}
            onChange={e => onVcsProviderSelect(e.target.value)}
          >
            <option value="">VCS Provider 없음</option>
            {vcsProviders.map(p => (
              <option key={p.id} value={p.id}>
                {p.name} ({p.app_name})
              </option>
            ))}
          </select>
        </div>

        {/* Migration summary */}
        <div className="rounded-md bg-muted p-3 text-sm space-y-1" data-testid="migration-summary">
          <p className="font-medium">마이그레이션 요약</p>
          <p>TFC 프로젝트: {tfcProjectName}</p>
          <p>선택 워크스페이스: {selectedWorkspaceCount}개</p>
          <p>대상 프로젝트: {selectedProject?.name || '선택되지 않음'}</p>
          <p>VCS Provider: {vcsProviders.find(p => p.id === vcsProviderId)?.name || '없음'}</p>
        </div>

        <Button onClick={onStart} disabled={!targetProjectId || loading}>
          {loading ? '시작 중...' : '마이그레이션 시작'}
        </Button>
      </div>
    </MigrationStep>
  )
}
