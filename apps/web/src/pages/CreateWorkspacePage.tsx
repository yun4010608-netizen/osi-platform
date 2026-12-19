import { useState, useMemo } from 'react'
import { useParams, useNavigate } from 'react-router-dom'
import { ChevronLeft, ChevronRight, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { WizardStepper, type StepInfo } from '@/components/workspace/wizard/WizardStepper'
import { WizardStepChooseType, type WorkflowType } from '@/components/workspace/wizard/WizardStepChooseType'
import { WizardStepConnectVCS } from '@/components/workspace/wizard/WizardStepConnectVCS'
import { useVCSProviders } from '@/hooks/useVCSProviders'
import { useOrganization } from '@/hooks/useOrganization'
import { WizardStepChooseRepo } from '@/components/workspace/wizard/WizardStepChooseRepo'
import { WizardStepConfigureSettings, type WorkspaceSettings } from '@/components/workspace/wizard/WizardStepConfigureSettings'
import { WizardStepVariables, type WizardVariable } from '@/components/workspace/wizard/WizardStepVariables'
import { workspaceApi } from '@/services/workspace-api'
import { getApiErrorMessage, getApiErrorStatus } from '@/utils/api-error'
import { useToast } from '@/hooks/use-toast'
import { repoLabel } from '@/lib/workspace-display'

const ALL_STEPS: StepInfo[] = [
  { label: '유형 선택' },
  { label: 'VCS 연결' },
  { label: '저장소 선택' },
  { label: '설정 구성' },
  { label: '변수 설정' },
]

const CLI_STEPS: StepInfo[] = [
  { label: '유형 선택' },
  { label: '설정 구성' },
  { label: '변수 설정' },
]

function extractRepoName(url: string): string {
  try {
    const parts = url.replace(/\.git$/, '').split('/')
    return parts[parts.length - 1] || ''
  } catch {
    return ''
  }
}

export default function CreateWorkspacePage() {
  const { projectId } = useParams<{ projectId: string }>()
  const navigate = useNavigate()

  // VCS Providers
  const {
    providers: vcsProviders,
    loading: vcsLoading,
    error: vcsError,
    refetch: vcsRefetch,
  } = useVCSProviders()

  const { org } = useOrganization()
  const { toast } = useToast()

  // Wizard state
  const [currentStep, setCurrentStep] = useState(0)
  const [workflowType, setWorkflowType] = useState<WorkflowType | null>(null)
  const [vcsProvider, setVcsProvider] = useState<string | null>(null)
  const [repoUrl, setRepoUrl] = useState('')
  const [settings, setSettings] = useState<WorkspaceSettings>({
    name: '',
    description: '',
    tags: [],
    workingDirectory: '',
    branch: '',
    autoApply: false,
    triggerType: 'branch',
    triggerEnabled: true,
    fileTriggerEnabled: false,
    fileTriggerPatterns: '',
    prTriggerEnabled: true,
    autoApplyMode: 'disabled',
    includeSubmodules: false,
  })
  const [variables, setVariables] = useState<WizardVariable[]>([])
  const [creating, setCreating] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const isCli = workflowType === 'cli'
  const steps = isCli ? CLI_STEPS : ALL_STEPS

  // Map logical step index to actual step content
  const stepMapping = useMemo(() => {
    if (isCli) return [0, 3, 4] // chooseType, configure, variables
    return [0, 1, 2, 3, 4]
  }, [isCli])

  const actualStep = stepMapping[currentStep]

  // Completed steps tracking
  const completedSteps = useMemo(() => {
    const completed = new Set<number>()
    for (let i = 0; i < currentStep; i++) {
      completed.add(i)
    }
    return completed
  }, [currentStep])

  // Can proceed to next step?
  const canNext = useMemo(() => {
    switch (actualStep) {
      case 0: return workflowType !== null
      case 1: return vcsProvider !== null
      case 2: return repoUrl.trim().length > 0
      case 3: return settings.name.trim().length > 0
      case 4: return true
      default: return false
    }
  }, [actualStep, workflowType, vcsProvider, repoUrl, settings.name])

  const isLastStep = currentStep === steps.length - 1

  function handleNext() {
    if (!canNext) return
    if (isLastStep) {
      handleCreate()
      return
    }
    setCurrentStep(prev => prev + 1)
  }

  function handlePrev() {
    if (currentStep > 0) {
      setCurrentStep(prev => prev - 1)
    }
  }

  function handleWorkflowTypeChange(type: WorkflowType) {
    setWorkflowType(type)
    // Reset VCS-related state when switching
    if (type === 'cli') {
      setVcsProvider(null)
      setRepoUrl('')
    }
  }

  function handleRepoUrlChange(url: string, branch?: string) {
    setRepoUrl(url)
    // Auto-set branch from selected repo's default_branch
    if (branch) {
      setSettings(prev => ({ ...prev, branch }))
    }
    // Auto-generate workspace name from repo URL
    const repoName = extractRepoName(url)
    if (repoName && !settings.name) {
      setSettings(prev => ({ ...prev, name: repoName }))
    }
  }

  async function handleCreate() {
    if (!projectId || !org) return
    setCreating(true)
    setError(null)
    try {
      const payload: Record<string, unknown> = {
        name: settings.name.trim(),
        description: settings.description || undefined,
        project_id: projectId,
        organization_id: org.id,
        auto_apply: settings.autoApply,
        tags: settings.tags.length > 0 ? settings.tags : undefined,
      }

      if (!isCli) {
        if (repoUrl) payload.vcs_repo_url = repoUrl
        if (settings.branch) payload.vcs_branch = settings.branch
        if (vcsProvider) payload.vcs_provider_id = vcsProvider

        // VCS 트리거 설정
        payload.trigger_type = settings.triggerType
        payload.trigger_enabled = settings.triggerEnabled
        payload.file_trigger_enabled = settings.fileTriggerEnabled
        payload.file_trigger_patterns = settings.fileTriggerPatterns
          .split('\n')
          .map(p => p.trim())
          .filter(Boolean)
        payload.pr_trigger_enabled = settings.prTriggerEnabled
        payload.auto_apply_mode = settings.autoApplyMode
        payload.include_submodules = settings.includeSubmodules
      }
      if (settings.workingDirectory) payload.working_directory = settings.workingDirectory

      const { data } = await workspaceApi.create(payload)

      // 마법사에서 넣은 변수를 만든다 (지금까지는 모아 두기만 하고 보내지 않았다)
      let failed = 0
      for (const v of variables) {
        try {
          await workspaceApi.createVariable(data.id, { key: v.key, value: v.value, category: 'terraform', sensitive: v.sensitive })
        } catch {
          failed += 1
        }
      }
      if (failed > 0) {
        toast({
          variant: 'destructive',
          title: `변수 ${failed}개를 만들지 못했습니다`,
          description: '워크스페이스는 만들어졌습니다. 변수 탭에서 다시 추가하세요.',
        })
        navigate(`/workspaces/${data.id}?tab=variables`)
        return
      }
      navigate(`/workspaces/${data.id}`)
    } catch (err: unknown) {
      if (getApiErrorStatus(err) === 409) {
        setError('이미 동일한 이름의 워크스페이스가 존재합니다.')
      } else {
        setError(getApiErrorMessage(err, '워크스페이스를 생성할 수 없습니다.'))
      }
    } finally {
      setCreating(false)
    }
  }

  function renderStep() {
    switch (actualStep) {
      case 0:
        return <WizardStepChooseType value={workflowType} onChange={handleWorkflowTypeChange} />
      case 1:
        return (
          <WizardStepConnectVCS
            value={vcsProvider}
            onChange={setVcsProvider}
            providers={vcsProviders}
            loading={vcsLoading}
            error={vcsError}
            onRetry={vcsRefetch}
          />
        )
      case 2:
        return (
          <WizardStepChooseRepo
            providerId={vcsProvider}
            value={repoUrl}
            branch={settings.branch}
            onChange={handleRepoUrlChange}
          />
        )
      case 3:
        return <WizardStepConfigureSettings value={settings} onChange={setSettings} />
      case 4:
        return <WizardStepVariables variables={variables} onChange={setVariables} />
      default:
        return null
    }
  }

  // 단계 설명: 끝난 단계는 고른 값을 보여 준다
  const providerName = vcsProviders.find((p) => p.id === vcsProvider)?.name
  const describedSteps: StepInfo[] = steps.map((step, index) => {
    const logical = stepMapping[index]
    const done = index < currentStep
    const description =
      logical === 0 ? (workflowType ? (workflowType === 'cli' ? 'CLI 기반' : 'VCS 연동') : '버전 관리 · CLI') :
      logical === 1 ? (done && providerName ? providerName : 'GitHub App') :
      logical === 2 ? (repoUrl ? repoLabel(repoUrl) : '저장소 고르기') :
      logical === 3 ? (done && settings.name ? settings.name : '이름 · 트리거 · Apply 정책') :
      variables.length > 0 ? `${variables.length}개` : '선택 사항'
    return { ...step, description }
  })

  const applyLabel = { disabled: '항상 승인', vcs: 'VCS만 자동', all: '전체 자동' }[settings.autoApplyMode]
  const patternCount = settings.fileTriggerPatterns.split('\n').filter((p) => p.trim()).length
  const triggerSummary = isCli
    ? 'CLI 로 실행'
    : [
        settings.triggerEnabled ? (settings.triggerType === 'tag' ? 'Tag push' : 'Branch push') : 'push 트리거 꺼짐',
        settings.fileTriggerEnabled && patternCount > 0 ? `패턴 ${patternCount}개` : null,
        settings.prTriggerEnabled ? 'PR Plan' : null,
      ].filter(Boolean).join(' · ')

  return (
    <div className="flex flex-wrap items-start gap-6">
      <aside className="flex-[0_0_220px]">
        <WizardStepper steps={describedSteps} currentStep={currentStep} completedSteps={completedSteps} />
      </aside>

      <div className="flex min-w-0 flex-[999_1_520px] flex-col gap-5">
        <div className="flex flex-col gap-1">
          <p className="font-mono text-xs text-muted-foreground">
            {currentStep + 1}단계 / {steps.length}
          </p>
          <h1 className="text-[26px] font-semibold leading-tight tracking-[-0.02em]">새 워크스페이스</h1>
          <p className="text-muted-foreground">나중에 워크스페이스 설정에서 모두 바꿀 수 있습니다.</p>
        </div>

        <div className="min-h-[300px] rounded-card border bg-card p-6">{renderStep()}</div>

        {error && (
          <div role="alert" className="rounded-lg border border-danger-line bg-danger-bg p-3 text-sm text-danger">
            {error}
          </div>
        )}

        <div className="flex flex-wrap items-center justify-between gap-3">
          <Button variant="outline" onClick={handlePrev} disabled={currentStep === 0 || creating}>
            <ChevronLeft className="h-4 w-4" />
            이전
          </Button>

          <div className="flex gap-2">
            {actualStep === 3 && !isLastStep && (
              <Button variant="outline" onClick={handleCreate} disabled={!canNext || creating}>
                변수 없이 만들기
              </Button>
            )}
            <Button onClick={handleNext} disabled={!canNext || creating}>
              {creating ? (
                <>
                  <Loader2 className="h-4 w-4 animate-spin" />
                  생성 중...
                </>
              ) : isLastStep ? (
                '워크스페이스 생성'
              ) : (
                <>
                  다음{actualStep === 3 ? ': 변수' : ''}
                  <ChevronRight className="h-4 w-4" />
                </>
              )}
            </Button>
          </div>
        </div>
      </div>

      <aside aria-label="설정 요약" className="flex min-w-0 flex-[1_1_260px] flex-col gap-3 rounded-card border bg-card p-5">
        <p className="text-xs font-semibold tracking-[0.04em] text-muted-foreground">미리보기</p>
        <p className="break-all font-mono text-[15px] font-semibold">{settings.name || '이름 없음'}</p>
        <dl className="grid grid-cols-[auto_1fr] gap-x-3.5 gap-y-2 text-[13px]">
          <dt className="text-muted-foreground">저장소</dt>
          <dd className="break-all font-mono text-xs leading-5">{isCli ? 'CLI 기반 · VCS 없음' : repoUrl ? repoLabel(repoUrl) : '—'}</dd>
          <dt className="text-muted-foreground">경로</dt>
          <dd className="break-all font-mono text-xs leading-5">
            {settings.workingDirectory || '/'}
            {settings.branch ? ` @ ${settings.branch}` : ''}
          </dd>
          <dt className="text-muted-foreground">트리거</dt>
          <dd>{triggerSummary}</dd>
          <dt className="text-muted-foreground">Apply</dt>
          <dd>{applyLabel}</dd>
          <dt className="text-muted-foreground">변수</dt>
          <dd>{variables.length > 0 ? `${variables.length}개` : '없음'}</dd>
        </dl>
      </aside>
    </div>
  )
}
