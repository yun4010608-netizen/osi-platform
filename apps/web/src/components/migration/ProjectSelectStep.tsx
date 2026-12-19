import { useState, useEffect, useCallback } from 'react'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { MigrationStep } from './MigrationStep'
import { migrationApi } from '@/services/migration-api'
import type { TFCProject } from '@/types/migration'

interface ProjectSelectStepProps {
  apiKey: string
  organization: string
  selectedProject: TFCProject | null
  onSelect: (project: TFCProject) => void
  onNext: () => void
}

export function ProjectSelectStep({ apiKey, organization, selectedProject, onSelect, onNext }: ProjectSelectStepProps) {
  const [projects, setProjects] = useState<TFCProject[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const fetchProjects = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await migrationApi.listProjects(apiKey, organization)
      setProjects(data.projects)
    } catch {
      setError('프로젝트 목록을 불러올 수 없습니다.')
    } finally {
      setLoading(false)
    }
  }, [apiKey, organization])

  useEffect(() => {
    fetchProjects()
  }, [fetchProjects])

  return (
    <MigrationStep title="TFC 프로젝트" description="옮길 Terraform Cloud 프로젝트를 고르세요.">
      <div className="space-y-4">
        {loading && <p className="text-sm text-muted-foreground">로딩 중...</p>}

        {error && (
          <div className="space-y-2">
            <div className="rounded-inner border border-danger-line bg-danger-bg p-3 text-sm text-danger" role="alert">
              {error}
            </div>
            <Button variant="outline" onClick={fetchProjects}>재시도</Button>
          </div>
        )}

        {!loading && !error && (
          <div className="space-y-2">
            {projects.map(project => (
              <button
                key={project.id}
                type="button"
                data-testid={`project-${project.id}`}
                className={`w-full text-left rounded-md border p-3 cursor-pointer hover:bg-muted/50 ${
                  selectedProject?.id === project.id ? 'border-primary bg-muted' : ''
                }`}
                onClick={() => onSelect(project)}
              >
                <div className="flex items-center justify-between">
                  <span className="font-medium text-sm">{project.name}</span>
                  <Badge variant="outline">{project.workspace_count} 워크스페이스</Badge>
                </div>
                {project.description && (
                  <p className="text-xs text-muted-foreground mt-1">{project.description}</p>
                )}
              </button>
            ))}
          </div>
        )}

        <Button onClick={onNext} disabled={!selectedProject}>
          다음
        </Button>
      </div>
    </MigrationStep>
  )
}
