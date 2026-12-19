import { useState, useEffect } from 'react'
import { Check, Info } from 'lucide-react'
import { PageHeader } from '@/components/osi/PageHeader'
import { cn } from '@/lib/utils'
import { useMigrationWizard } from '@/hooks/useMigrationWizard'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useVCSProviders } from '@/hooks/useVCSProviders'
import { ApiKeyStep } from '@/components/migration/ApiKeyStep'
import { ProjectSelectStep } from '@/components/migration/ProjectSelectStep'
import { WorkspaceSelectStep } from '@/components/migration/WorkspaceSelectStep'
import { TargetProjectStep } from '@/components/migration/TargetProjectStep'
import { MigrationProgressStep } from '@/components/migration/MigrationProgressStep'
import { migrationApi } from '@/services/migration-api'
import { projectApi } from '@/services/project-api'
import type { Project } from '@/types'

const STEP_LABELS = ['API 키', 'TFC 프로젝트', '워크스페이스', '대상 프로젝트', '옮기기']

export default function MigrationWizardPage() {
  const wizard = useMigrationWizard()
  const { userRole } = useOsiAuth()
  const { providers: vcsProviders } = useVCSProviders()
  const [platformProjects, setPlatformProjects] = useState<Project[]>([])
  const [startingJob, setStartingJob] = useState(false)

  // Load platform projects when reaching step 4
  useEffect(() => {
    if (wizard.step === 4) {
      projectApi.list().then(({ data }) => {
        setPlatformProjects(data.items ?? [])
      }).catch(() => {
        // handled in component
      })
    }
  }, [wizard.step])

  const handleValidated = (organizations: string[]) => {
    wizard.setOrganizations(organizations)
    wizard.setSelectedOrganization(organizations[0])
    wizard.setStep(2)
  }

  const handleStartMigration = async () => {
    if (!wizard.selectedProject || !wizard.targetProjectId) return
    setStartingJob(true)
    try {
      const { data } = await migrationApi.createJob({
        tfc_api_key: wizard.apiKey,
        tfc_organization: wizard.selectedOrganization,
        tfc_project_id: wizard.selectedProject.id,
        workspace_ids: wizard.selectedWorkspaceIds,
        target_project_id: wizard.targetProjectId,
        ...(wizard.vcsProviderId ? { vcs_provider_id: wizard.vcsProviderId } : {}),
      })
      wizard.setJobId(data.id)
      wizard.setStep(5)
    } catch {
      // error handling in component
    } finally {
      setStartingJob(false)
    }
  }

  // 서버는 /migration/* 을 관리자에게만 연다 (그 밖에는 403)
  if (userRole !== 'administrator') {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title="Terraform Cloud에서 가져오기" description="워크스페이스 설정, 변수, State 버전, 실행 이력을 옮깁니다." />
        <p className="rounded-card border bg-card px-5 py-8 text-center text-sm text-muted-foreground">마이그레이션은 관리자만 할 수 있습니다.</p>
      </div>
    )
  }

  // 끝난 단계는 고른 값을 보여 준다
  const targetName = platformProjects.find((p) => p.id === wizard.targetProjectId)?.name
  const stepNotes = [
    wizard.selectedOrganization || 'TFC 토큰 확인',
    wizard.selectedProject?.name ?? '가져올 프로젝트',
    wizard.selectedWorkspaceIds.length > 0 ? `${wizard.selectedWorkspaceIds.length}개 선택` : '옮길 워크스페이스',
    targetName ?? '옮겨 갈 프로젝트',
    wizard.step === 5 ? '진행 중' : '설정 · 변수 · State · 이력',
  ]

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title="Terraform Cloud에서 가져오기"
        description="워크스페이스 설정, 변수, State 버전, 실행 이력을 옮깁니다."
      />

      <ol aria-label="마이그레이션 단계" className="grid grid-cols-[repeat(auto-fit,minmax(min(170px,100%),1fr))] gap-2">
        {STEP_LABELS.map((label, i) => {
          const n = i + 1
          const done = n < wizard.step
          const current = n === wizard.step
          return (
            <li
              key={label}
              aria-current={current ? 'step' : undefined}
              className={cn(
                'flex items-start gap-2.5 rounded-inner px-3.5 py-3',
                done && 'bg-muted',
                current && 'bg-card shadow-sm ring-[1.5px] ring-foreground',
                !done && !current && 'border border-dashed border-input',
              )}
            >
              <span
                className={cn(
                  'flex h-6 w-6 flex-none items-center justify-center rounded-full font-mono text-xs font-semibold',
                  done && 'bg-foreground text-signal',
                  current && 'bg-foreground text-background',
                  !done && !current && 'border border-input text-muted-foreground',
                )}
              >
                {done ? <Check className="h-3 w-3" strokeWidth={3} aria-hidden="true" /> : n}
              </span>
              <span className="flex min-w-0 flex-col">
                <span className={cn('text-sm', current ? 'font-semibold' : 'font-medium', !done && !current && 'text-muted-foreground')}>
                  {label}
                  {done && <span className="sr-only"> (끝남)</span>}
                </span>
                <span className="truncate text-xs text-muted-foreground">{stepNotes[i]}</span>
              </span>
            </li>
          )
        })}
      </ol>

      {/* Step content */}
      {wizard.step === 1 && (
        <ApiKeyStep
          apiKey={wizard.apiKey}
          onApiKeyChange={wizard.setApiKey}
          onValidated={handleValidated}
        />
      )}

      {wizard.step === 2 && (
        <ProjectSelectStep
          apiKey={wizard.apiKey}
          organization={wizard.selectedOrganization}
          selectedProject={wizard.selectedProject}
          onSelect={wizard.setSelectedProject}
          onNext={() => wizard.setStep(3)}
        />
      )}

      {wizard.step === 3 && wizard.selectedProject && (
        <WorkspaceSelectStep
          apiKey={wizard.apiKey}
          projectId={wizard.selectedProject.id}
          organization={wizard.selectedOrganization}
          workspaces={wizard.workspaces}
          selectedIds={wizard.selectedWorkspaceIds}
          onWorkspacesLoaded={wizard.setWorkspaces}
          onToggle={wizard.toggleWorkspace}
          onToggleAll={wizard.toggleAllWorkspaces}
          onNext={() => wizard.setStep(4)}
        />
      )}

      {wizard.step === 4 && wizard.selectedProject && (
        <TargetProjectStep
          tfcProjectName={wizard.selectedProject.name}
          selectedWorkspaceCount={wizard.selectedWorkspaceIds.length}
          platformProjects={platformProjects}
          targetProjectId={wizard.targetProjectId}
          onSelect={wizard.setTargetProjectId}
          vcsProviders={vcsProviders}
          vcsProviderId={wizard.vcsProviderId}
          onVcsProviderSelect={wizard.setVcsProviderId}
          onStart={handleStartMigration}
          loading={startingJob}
        />
      )}

      {wizard.step === 5 && wizard.jobId && (
        <MigrationProgressStep jobId={wizard.jobId} />
      )}

      <p className="flex items-start gap-2 rounded-inner border bg-card px-4 py-3 text-[13px] text-ink-2 dark:text-muted-foreground">
        <Info className="mt-0.5 h-4 w-4 flex-none text-info" aria-hidden="true" />
        Terraform Cloud 쪽 워크스페이스는 건드리지 않습니다. 옮긴 뒤 코드의 backend 설정을 바꾸기 전까지는 양쪽에서 같은 State 를
        바꾸지 않도록 TFC 워크스페이스를 잠가 두세요.
      </p>
    </div>
  )
}
