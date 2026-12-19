import { useState, useEffect, useRef, useCallback } from 'react'
import { useNavigate } from 'react-router-dom'
import { AlertCircle, GitBranch, Globe, Lock, RefreshCw, Search } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { Switch } from '@/components/ui/switch'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useVCSProviders } from '@/hooks/useVCSProviders'
import { adminApi } from '@/services/admin-api'
import { workspaceApi } from '@/services/workspace-api'
import { projectApi } from '@/services/project-api'
import { VCSTriggerSettings } from '@/components/workspace/VCSTriggerSettings'
import { DestroyRunDialog } from '@/components/workspace/DestroyRunDialog'
import { ForceUnlockDialog } from '@/components/workspace/ForceUnlockDialog'
import { lockApi, type LockInfo } from '@/services/lock-api'
import { formatRelativeTime } from '@/lib/format'
import type { AutoApplyMode, Workspace, GitHubRepo, Project } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface WorkspaceSettingsProps {
  workspace: Workspace
}

/** 워크스페이스 설정 탭 */
export function WorkspaceSettings({ workspace }: WorkspaceSettingsProps) {
  const navigate = useNavigate()
  const { hasPermission } = useOsiAuth()
  const canEdit = hasPermission('workspace:update')
  const canDelete = hasPermission('workspace:delete')

  const { providers, loading: providersLoading } = useVCSProviders()

  const [name, setName] = useState(workspace.name)
  const [description, setDescription] = useState(workspace.description)
  const [projectId, setProjectId] = useState(workspace.project_id ?? '')
  const [vcsRepoUrl, setVcsRepoUrl] = useState(workspace.vcs_repo_url ?? '')
  const [branch, setBranch] = useState(workspace.vcs_branch ?? '')
  const [workingDirectory, setWorkingDirectory] = useState(workspace.working_directory ?? '')
  const [opentofuVersion, setOpentofuVersion] = useState(workspace.opentofu_version ?? '')
  const [planAiSummaryEnabled, setPlanAiSummaryEnabled] = useState(
    workspace.plan_ai_summary_enabled ?? false,
  )

  const [projects, setProjects] = useState<Project[]>([])
  const [projectsLoading, setProjectsLoading] = useState(false)

  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  const [saveSuccess, setSaveSuccess] = useState(false)

  const [deleteOpen, setDeleteOpen] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState<string | null>(null)
  const [confirmName, setConfirmName] = useState('')
  const [destroyOpen, setDestroyOpen] = useState(false)

  // Repo selection state (for VCS Provider linked workspaces)
  const [repoSelectOpen, setRepoSelectOpen] = useState(false)
  const [repos, setRepos] = useState<GitHubRepo[]>([])
  const [reposLoading, setReposLoading] = useState(false)
  const [reposError, setReposError] = useState<string | null>(null)
  const [repoSearch, setRepoSearch] = useState('')
  const debounceRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  const providerName = workspace.vcs_provider_id
    ? providers.find(p => p.id === workspace.vcs_provider_id)?.name ?? null
    : null

  // 프로젝트 목록 조회
  useEffect(() => {
    setProjectsLoading(true)
    projectApi.list()
      .then(({ data }) => setProjects(data.items ?? []))
      .catch(() => {})
      .finally(() => setProjectsLoading(false))
  }, [])

  const fetchRepos = useCallback(async (searchTerm?: string) => {
    if (!workspace.vcs_provider_id) return
    setReposLoading(true)
    setReposError(null)
    try {
      const { data } = await adminApi.getVCSProviderRepos(
        workspace.vcs_provider_id,
        searchTerm || undefined,
      )
      setRepos(data)
    } catch (err: unknown) {
      setReposError(getApiErrorMessage(err, '저장소 목록을 불러올 수 없습니다.'))
    } finally {
      setReposLoading(false)
    }
  }, [workspace.vcs_provider_id])

  // Debounced search for repo selection
  useEffect(() => {
    if (!repoSelectOpen || !workspace.vcs_provider_id) return

    if (debounceRef.current) {
      clearTimeout(debounceRef.current)
    }

    debounceRef.current = setTimeout(() => {
      fetchRepos(repoSearch || undefined)
    }, 300)

    return () => {
      if (debounceRef.current) {
        clearTimeout(debounceRef.current)
      }
    }
  }, [repoSearch, repoSelectOpen, workspace.vcs_provider_id, fetchRepos])

  function handleOpenRepoSelect() {
    setRepoSelectOpen(true)
    setRepoSearch('')
    fetchRepos()
  }

  function handleSelectRepo(repo: GitHubRepo) {
    setVcsRepoUrl(repo.html_url)
    setBranch(repo.default_branch)
    setRepoSelectOpen(false)
  }

  async function handleSave(e: React.FormEvent) {
    e.preventDefault()
    setSaving(true)
    setSaveError(null)
    setSaveSuccess(false)
    try {
      await workspaceApi.update(workspace.id, {
        name: name.trim(),
        description,
        vcs_repo_url: vcsRepoUrl,
        vcs_branch: branch,
        working_directory: workingDirectory,
        opentofu_version: opentofuVersion,
        plan_ai_summary_enabled: planAiSummaryEnabled,
        ...(projectId !== workspace.project_id ? { project_id: projectId } : {}),
      })
      setSaveSuccess(true)
    } catch (err: unknown) {
      setSaveError(getApiErrorMessage(err, '설정을 저장할 수 없습니다.'))
    } finally {
      setSaving(false)
    }
  }

  async function handleDelete() {
    setDeleting(true)
    setDeleteError(null)
    try {
      await workspaceApi.delete(workspace.id)
      navigate('/')
    } catch (err: unknown) {
      setDeleteError(getApiErrorMessage(err, '워크스페이스를 삭제할 수 없습니다.'))
    } finally {
      setDeleting(false)
    }
  }

  if (!canEdit) {
    return (
      <div className="flex items-center justify-center py-12 text-sm text-muted-foreground">
        설정을 변경할 권한이 없습니다.
      </div>
    )
  }

  const sections = [
    { id: 'ws-set-general', label: '일반' },
    { id: 'ws-set-vcs', label: 'VCS · 트리거' },
    { id: 'ws-set-approval', label: '승인' },
    { id: 'ws-set-lock', label: '잠금' },
    ...(canDelete ? [{ id: 'ws-set-danger', label: '위험 영역' }] : []),
  ]

  return (
    <div className="flex flex-wrap items-start gap-6">
      <nav aria-label="설정 섹션" className="flex flex-[0_0_180px] flex-col gap-0.5 md:sticky md:top-4">
        {sections.map((s) => (
          <a
            key={s.id}
            href={`#${s.id}`}
            className="rounded-[7px] px-3 py-2 text-sm text-ink-2 hover:bg-muted hover:text-foreground dark:text-muted-foreground"
          >
            {s.label}
          </a>
        ))}
      </nav>

      <div className="flex min-w-0 flex-[1_1_560px] flex-col gap-5">
      <section id="ws-set-general" aria-labelledby="ws-set-general-h" className="scroll-mt-4 rounded-card border bg-card p-6">
        <h2 id="ws-set-general-h" className="mb-5 text-base font-semibold">일반</h2>
          <form onSubmit={handleSave} className="flex flex-col gap-5">
            <div className="grid gap-4 md:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="ws-name">이름</Label>
                <Input id="ws-name" value={name} onChange={e => setName(e.target.value)} required />
                <p className="text-xs text-muted-foreground">이름을 바꾸면 State 객체도 새 경로로 옮겨집니다</p>
              </div>

              <div className="flex flex-col gap-1.5">
                <Label htmlFor="ws-project">프로젝트</Label>
                {projectsLoading ? (
                  <Skeleton className="h-10 w-full" />
                ) : projects.length > 0 ? (
                  <select
                    id="ws-project"
                    value={projectId}
                    onChange={e => setProjectId(e.target.value)}
                    className="flex h-10 w-full items-center rounded-lg border border-input bg-card px-3 text-sm focus:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    {projects.map(p => (
                      <option key={p.id} value={p.id}>{p.name}</option>
                    ))}
                  </select>
                ) : (
                  <p className="text-sm text-muted-foreground">프로젝트 목록을 불러올 수 없습니다.</p>
                )}
                <p className="text-xs text-muted-foreground">다른 프로젝트로 옮겨도 State 데이터는 영향받지 않습니다</p>
              </div>

              <div className="flex flex-col gap-1.5">
                <Label htmlFor="ws-version">OpenTofu 버전</Label>
                <Input id="ws-version" value={opentofuVersion} onChange={e => setOpentofuVersion(e.target.value)} placeholder="1.11.5" className="font-mono" />
              </div>

              <div className="flex flex-col gap-1.5">
                <Label htmlFor={workspace.vcs_provider_id ? 'ws-dir' : 'ws-dir-no-vcs'}>작업 디렉토리</Label>
                <Input
                  id={workspace.vcs_provider_id ? 'ws-dir' : 'ws-dir-no-vcs'}
                  value={workingDirectory}
                  onChange={e => setWorkingDirectory(e.target.value)}
                  placeholder="/"
                  className="font-mono"
                />
              </div>
            </div>

            <div className="flex flex-col gap-1.5">
              <Label htmlFor="ws-desc">설명</Label>
              <Textarea id="ws-desc" value={description} onChange={e => setDescription(e.target.value)} rows={2} />
            </div>

            {/* 저장소: VCS Provider 와 연결돼 있으면 목록에서 고르고, 아니면 주소를 직접 적는다 */}
            {workspace.vcs_provider_id ? (
              <div className="flex flex-col gap-3 rounded-inner border bg-background p-4">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex min-w-0 flex-col">
                    <span className="text-xs text-muted-foreground">VCS Provider</span>
                    {providersLoading ? (
                      <Skeleton className="h-5 w-40" />
                    ) : (
                      <span className="text-sm font-medium">{providerName ?? workspace.vcs_provider_id}</span>
                    )}
                  </div>
                  <Button type="button" variant="outline" size="sm" onClick={handleOpenRepoSelect}>
                    저장소 변경
                  </Button>
                </div>
                <div className="grid gap-4 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="ws-repo">연결된 저장소</Label>
                    <Input id="ws-repo" value={vcsRepoUrl} readOnly className="bg-muted font-mono" placeholder="저장소를 선택하세요" />
                  </div>
                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="ws-branch-vcs">브랜치</Label>
                    <Input id="ws-branch-vcs" value={branch} onChange={e => setBranch(e.target.value)} placeholder="main" className="font-mono" />
                  </div>
                </div>
              </div>
            ) : (
              <div className="grid gap-4 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="ws-vcs">VCS 저장소 URL</Label>
                  <Input id="ws-vcs" value={vcsRepoUrl} onChange={e => setVcsRepoUrl(e.target.value)} placeholder="https://github.com/org/repo" className="font-mono" />
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="ws-branch">브랜치</Label>
                  <Input id="ws-branch" value={branch} onChange={e => setBranch(e.target.value)} placeholder="main" className="font-mono" />
                </div>
              </div>
            )}

            <div className="flex flex-col divide-y rounded-inner border">
              <div className="flex items-start justify-between gap-4 px-4 py-3">
                <div className="flex flex-col gap-0.5">
                  <Label htmlFor="ws-plan-ai-summary">AI Plan 요약</Label>
                  <span className="text-xs text-muted-foreground">
                    Plan 이 끝나면 변경 내용을 자연어로 요약합니다. 켜면 민감 값을 뺀 Plan 변경 요약이 Anthropic Claude API 로
                    전송됩니다. 플랫폼에 API 키가 설정된 경우에만 동작합니다.
                  </span>
                </div>
                <Switch id="ws-plan-ai-summary" checked={planAiSummaryEnabled} onCheckedChange={setPlanAiSummaryEnabled} />
              </div>
            </div>

            {saveError && <p role="alert" className="text-sm text-danger">{saveError}</p>}
            {saveSuccess && <p className="text-sm text-success">설정이 저장되었습니다.</p>}

            <div className="flex justify-end">
              <Button type="submit" disabled={saving || !name.trim()}>
                {saving ? '저장 중...' : '변경 사항 저장'}
              </Button>
            </div>
          </form>
      </section>

      {/* Repo selection dialog */}
      <Dialog open={repoSelectOpen} onOpenChange={setRepoSelectOpen}>
        <DialogContent className="max-w-2xl max-h-[80vh] overflow-hidden flex flex-col">
          <DialogHeader>
            <DialogTitle>저장소 변경</DialogTitle>
            <DialogDescription>연결할 저장소를 선택하세요.</DialogDescription>
          </DialogHeader>

          <div className="relative">
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              placeholder="저장소 검색..."
              value={repoSearch}
              onChange={e => setRepoSearch(e.target.value)}
              className="pl-9"
            />
          </div>

          <div className="flex-1 overflow-y-auto space-y-2 py-2">
            {reposLoading && (
              <div className="space-y-3">
                {[1, 2, 3].map(i => (
                  <div key={i} className="flex items-center gap-4 rounded-lg border border-border p-4">
                    <div className="flex-1 space-y-2">
                      <Skeleton className="h-4 w-48" />
                      <Skeleton className="h-3 w-64" />
                    </div>
                    <Skeleton className="h-5 w-14" />
                  </div>
                ))}
              </div>
            )}

            {!reposLoading && reposError && (
              <div className="flex flex-col items-center gap-4 rounded-lg border border-destructive/50 bg-destructive/10 p-8 text-center">
                <AlertCircle className="h-8 w-8 text-destructive" />
                <p className="text-sm text-destructive">{reposError}</p>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => fetchRepos(repoSearch || undefined)}
                >
                  <RefreshCw className="mr-1 h-4 w-4" />
                  다시 시도
                </Button>
              </div>
            )}

            {!reposLoading && !reposError && repos.length === 0 && (
              <div className="flex flex-col items-center gap-2 rounded-lg border border-border p-8 text-center">
                <Search className="h-8 w-8 text-muted-foreground" />
                <p className="text-sm font-medium">접근 가능한 저장소가 없습니다</p>
                <p className="text-xs text-muted-foreground">
                  GitHub App 설치 설정을 확인하세요.
                </p>
              </div>
            )}

            {!reposLoading && !reposError && repos.length > 0 && repos.map(repo => {
              const isSelected = vcsRepoUrl === repo.html_url
              return (
                <button
                  key={repo.id}
                  type="button"
                  onClick={() => handleSelectRepo(repo)}
                  className={cn(
                    'flex w-full items-center gap-4 rounded-lg border-2 p-4 text-left transition-colors hover:bg-accent/50',
                    isSelected
                      ? 'border-primary bg-primary/5'
                      : 'border-border',
                  )}
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="truncate font-medium">{repo.full_name}</span>
                      <Badge
                        variant={repo.private ? 'secondary' : 'outline'}
                        className="shrink-0"
                      >
                        {repo.private ? (
                          <><Lock className="mr-1 h-3 w-3" />Private</>
                        ) : (
                          <><Globe className="mr-1 h-3 w-3" />Public</>
                        )}
                      </Badge>
                    </div>
                    {repo.description && (
                      <p className="mt-1 truncate text-sm text-muted-foreground">
                        {repo.description}
                      </p>
                    )}
                  </div>
                  <div className="flex shrink-0 items-center gap-1 text-xs text-muted-foreground">
                    <GitBranch className="h-3 w-3" />
                    {repo.default_branch}
                  </div>
                </button>
              )
            })}
          </div>

          <DialogFooter>
            <Button variant="outline" onClick={() => setRepoSelectOpen(false)}>
              취소
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* VCS 트리거 설정 (Req 9.1, 9.6) */}
      <section id="ws-set-vcs" className="scroll-mt-4">
        {workspace.vcs_provider_id ? (
          <VCSTriggerSettings workspaceId={workspace.id} hasVCSProvider />
        ) : (
          <div className="rounded-card border bg-card p-6">
            <h2 className="mb-2 text-base font-semibold">VCS · 트리거</h2>
            <p className="text-[13px] text-muted-foreground">
              VCS Provider 와 연결된 워크스페이스만 push · PR 트리거를 쓸 수 있습니다. 연동 · 런타임에서 VCS 를 연결한 뒤 저장소를 고르세요.
            </p>
          </div>
        )}
      </section>

      <ApplyPolicySection workspace={workspace} canEdit={canEdit} canManage={hasPermission('workspace:manage_approvals')} />

      <LockSection workspaceId={workspace.id} workspaceName={workspace.name} />

      {canDelete && (
        <>
          <section
            id="ws-set-danger"
            aria-labelledby="ws-set-danger-h"
            className="scroll-mt-4 rounded-card border border-danger-line bg-card p-6"
          >
            <h2 id="ws-set-danger-h" className="mb-4 text-base font-semibold text-danger">위험 영역</h2>
            <div className="flex flex-col divide-y rounded-inner border">
              <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5">
                <div className="flex min-w-0 flex-col gap-0.5">
                  <span className="text-sm font-medium">Destroy Plan 실행</span>
                  <span className="text-xs text-muted-foreground">
                    관리 중인 리소스를 모두 삭제하는 Plan 을 만듭니다. Apply 전 승인 절차를 그대로 거칩니다.
                  </span>
                </div>
                <Button variant="dangerOutline" onClick={() => setDestroyOpen(true)}>Destroy Plan</Button>
              </div>
              <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5">
                <div className="flex min-w-0 flex-col gap-0.5">
                  <span className="text-sm font-medium">워크스페이스 삭제</span>
                  <span className="text-xs text-muted-foreground">
                    모든 Run 기록과 변수가 함께 삭제됩니다. 되돌릴 수 없습니다. 이름을 입력해 확인합니다.
                  </span>
                </div>
                <Button variant="destructive" onClick={() => { setConfirmName(''); setDeleteOpen(true) }}>
                  워크스페이스 삭제
                </Button>
              </div>
            </div>
          </section>

          <DestroyRunDialog
            workspaceId={workspace.id}
            workspaceName={workspace.name}
            open={destroyOpen}
            onOpenChange={setDestroyOpen}
          />

          <Dialog open={deleteOpen} onOpenChange={setDeleteOpen}>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>워크스페이스 삭제</DialogTitle>
                <DialogDescription>
                  <strong>{workspace.name}</strong> 워크스페이스를 정말 삭제하시겠습니까? 확인하려면 이름을 입력하세요.
                </DialogDescription>
              </DialogHeader>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="ws-delete-confirm">워크스페이스 이름</Label>
                <Input
                  id="ws-delete-confirm"
                  value={confirmName}
                  onChange={(e) => setConfirmName(e.target.value)}
                  placeholder={workspace.name}
                  autoComplete="off"
                  className="font-mono"
                />
              </div>
              {deleteError && <p role="alert" className="text-sm text-danger">{deleteError}</p>}
              <DialogFooter>
                <Button variant="outline" onClick={() => setDeleteOpen(false)} disabled={deleting}>
                  취소
                </Button>
                <Button
                  variant="destructive"
                  onClick={handleDelete}
                  disabled={deleting || confirmName !== workspace.name}
                >
                  {deleting ? '삭제 중...' : '삭제'}
                </Button>
              </DialogFooter>
            </DialogContent>
          </Dialog>
        </>
      )}
      </div>
    </div>
  )
}

/** 잠금: 지금 잠금을 가진 Run 과 강제 해제 */
const APPLY_MODES: { value: AutoApplyMode; label: string; hint: string }[] = [
  { value: 'disabled', label: '항상 승인', hint: '모든 Plan 은 사람이 승인해야 적용합니다' },
  { value: 'vcs', label: 'VCS push 만 자동', hint: 'push 로 시작된 Run 만 정책을 통과하면 바로 적용합니다' },
  { value: 'all', label: '전체 자동', hint: '정책을 통과하면 바로 적용합니다' },
]

/**
 * 적용 · 승인: Plan 뒤에 무엇이 Apply 를 시작하는지 한곳에서 정한다.
 * - 자동 적용(auto_apply_mode)은 Run 을 만들 수 있는 사람이 바꾼다.
 * - 승인 필수·승인 수는 관리자만 바꾼다 (operator 가 스스로 요건을 끄지 못하게).
 * 승인 필수가 켜져 있으면 자동 적용 설정과 상관없이 승인을 기다린다 (실행 엔진이 그렇게 판단한다).
 * 저장은 바뀐 부분만 각자의 API 로 보낸다. 둘 다 같은 값을 다시 보내도 결과가 같다.
 */
function ApplyPolicySection({ workspace, canEdit, canManage }: { workspace: Workspace; canEdit: boolean; canManage: boolean }) {
  const [saved, setSaved] = useState({
    mode: (workspace.auto_apply_mode ?? 'disabled') as AutoApplyMode,
    required: !!workspace.approval_required,
    count: Math.max(1, workspace.required_approvals ?? 1),
  })
  const [mode, setMode] = useState(saved.mode)
  const [required, setRequired] = useState(saved.required)
  const [count, setCount] = useState(saved.count)
  const [saving, setSaving] = useState(false)
  const [message, setMessage] = useState<string | null>(null)
  const [errors, setErrors] = useState<string[]>([])

  const modeChanged = canEdit && mode !== saved.mode
  const approvalChanged = canManage && (required !== saved.required || count !== saved.count)

  async function handleSave() {
    setSaving(true)
    setMessage(null)
    const failed: string[] = []
    const next = { ...saved }
    if (modeChanged) {
      try {
        await workspaceApi.updateVCSTrigger(workspace.id, { auto_apply_mode: mode })
        next.mode = mode
      } catch (err: unknown) {
        failed.push(getApiErrorMessage(err, '자동 적용 설정을 저장할 수 없습니다.'))
      }
    }
    if (approvalChanged) {
      try {
        await workspaceApi.updateApprovalSettings(workspace.id, { approval_required: required, required_approvals: count })
        next.required = required
        next.count = count
      } catch (err: unknown) {
        failed.push(getApiErrorMessage(err, '승인 설정을 저장할 수 없습니다.'))
      }
    }
    setSaved(next)
    setErrors(failed)
    if (failed.length === 0) setMessage('적용 · 승인 설정을 저장했습니다.')
    setSaving(false)
  }

  return (
    <section id="ws-set-approval" aria-labelledby="ws-set-approval-h" className="scroll-mt-4 rounded-card border bg-card p-6">
      <h2 id="ws-set-approval-h" className="mb-1 text-base font-semibold">적용 · 승인</h2>
      <p className="mb-5 text-[13px] text-muted-foreground">Plan 이 끝난 뒤 무엇이 Apply 를 시작하는지 정합니다.</p>
      <div className="flex flex-col gap-5">
        <div className="flex flex-col gap-2">
          <span id="ws-apply-mode-label" className="text-sm font-medium">자동 적용</span>
          <div role="radiogroup" aria-labelledby="ws-apply-mode-label" className="grid gap-2 md:grid-cols-3">
            {APPLY_MODES.map((m) => (
              <label
                key={m.value}
                className={cn(
                  'flex items-start gap-2.5 rounded-inner border p-3',
                  canEdit ? 'cursor-pointer' : 'cursor-not-allowed opacity-70',
                  mode === m.value ? 'border-foreground ring-1 ring-foreground' : 'hover:bg-muted/60',
                )}
              >
                <input
                  type="radio"
                  name="ws-apply-mode"
                  value={m.value}
                  checked={mode === m.value}
                  onChange={() => setMode(m.value)}
                  disabled={!canEdit || saving}
                  className="mt-0.5 accent-[hsl(var(--foreground))]"
                />
                <span className="flex flex-col">
                  <span className="text-sm font-medium">{m.label}</span>
                  <span className="text-xs text-muted-foreground">{m.hint}</span>
                </span>
              </label>
            ))}
          </div>
        </div>

        <div className="flex flex-col gap-3 rounded-inner border p-4">
          <div className="flex items-center justify-between gap-4">
            <div className="flex flex-col gap-0.5">
              <Label htmlFor="ws-approval-required">승인 필수</Label>
              <span className="text-xs text-muted-foreground">
                켜면 위 자동 적용 설정과 상관없이, 서로 다른 사람의 승인이 정한 수만큼 모여야 적용합니다.
              </span>
            </div>
            <Switch id="ws-approval-required" checked={required} onCheckedChange={setRequired} disabled={!canManage || saving} />
          </div>
          <div className="flex items-center gap-3">
            <Label htmlFor="ws-approval-count" className="shrink-0">필요한 승인 수</Label>
            <Input
              id="ws-approval-count"
              type="number"
              min={1}
              max={10}
              value={count}
              onChange={(e) => setCount(Math.min(10, Math.max(1, Number(e.target.value) || 1)))}
              disabled={!canManage || !required || saving}
              className="w-24 font-mono"
            />
          </div>
          {!canManage && <p className="text-xs text-muted-foreground">승인 필수와 승인 수는 관리자만 바꿀 수 있습니다.</p>}
        </div>

        {required && mode !== 'disabled' && (
          <p role="note" className="rounded-inner bg-muted px-3 py-2 text-[13px] text-ink-2 dark:text-muted-foreground">
            승인 필수가 켜져 있어 자동 적용은 일어나지 않습니다. 모든 Plan 이 승인을 기다립니다.
          </p>
        )}

        {(canEdit || canManage) && (
          <div>
            <Button onClick={handleSave} disabled={saving || (!modeChanged && !approvalChanged)}>
              {saving ? '저장 중...' : '저장'}
            </Button>
          </div>
        )}
        {errors.map((e) => (
          <p key={e} role="alert" className="text-[13px] text-danger">{e}</p>
        ))}
        {message && <p role="status" className="text-[13px] text-ink-2 dark:text-muted-foreground">{message}</p>}
      </div>
    </section>
  )
}

function LockSection({ workspaceId, workspaceName }: { workspaceId: string; workspaceName: string }) {
  const [lock, setLock] = useState<LockInfo | null>(null)
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [state, setState] = useState<'loading' | 'locked' | 'free' | 'error'>('loading')
  const [unlocking, setUnlocking] = useState(false)
  const [message, setMessage] = useState<string | null>(null)

  const load = useCallback(async () => {
    try {
      const { data } = await lockApi.getStatus(workspaceId)
      setLock(data.locked ? data.lock_info ?? null : null)
      setState(data.locked ? 'locked' : 'free')
    } catch {
      setState('error')
    }
  }, [workspaceId])

  useEffect(() => { load() }, [load])

  async function handleUnlock() {
    setUnlocking(true)
    setMessage(null)
    try {
      await lockApi.forceUnlock(workspaceId)
      setMessage('잠금이 해제되었습니다.')
      await load()
    } catch (err: unknown) {
      setMessage(getApiErrorMessage(err, '잠금을 해제할 수 없습니다.'))
    } finally {
      setConfirmOpen(false)
      setUnlocking(false)
    }
  }

  return (
    <section id="ws-set-lock" aria-labelledby="ws-set-lock-h" className="scroll-mt-4 rounded-card border bg-card p-6">
      <h2 id="ws-set-lock-h" className="mb-4 text-base font-semibold">잠금</h2>
      {state === 'locked' ? (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-inner border border-[#E7C59A] bg-warning-bg px-4 py-3.5">
          <div className="flex min-w-0 flex-col gap-0.5 text-[13px]">
            <span className="font-medium text-warning">
              {lock?.run_id ? <span className="font-mono">{lock.run_id}</span> : lock?.locked_by ?? '알 수 없는 작업'}
              {' '}이(가) 잠금을 보유 중입니다
            </span>
            <span className="text-xs text-ink-2 dark:text-muted-foreground">
              {lock?.locked_at && `${formatRelativeTime(lock.locked_at)}부터`}
              {lock?.operation && ` · ${lock.operation}`}
              {lock?.locked_by && lock?.run_id && ` · ${lock.locked_by}`}
            </span>
          </div>
          <Button variant="dangerOutline" onClick={() => setConfirmOpen(true)} disabled={unlocking}>
            {unlocking ? '해제 중...' : '강제 해제'}
          </Button>
        </div>
      ) : (
        <p className="text-[13px] text-muted-foreground">
          {state === 'loading' ? '잠금 상태를 확인하는 중…' : state === 'error' ? '잠금 상태를 확인하지 못했습니다.' : '지금은 잠금이 없습니다.'}
        </p>
      )}
      {message && <p className="mt-3 text-[13px] text-ink-2 dark:text-muted-foreground">{message}</p>}
      <p className="mt-3 text-xs leading-relaxed text-muted-foreground">
        강제 해제는 실행 엔진이 비정상 종료해 잠금이 남았을 때만 쓰세요. 진행 중인 Run 이 있으면 State 가 엇갈릴 수 있습니다.
      </p>
      <ForceUnlockDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        workspaceName={workspaceName}
        lock={lock}
        busy={unlocking}
        onConfirm={handleUnlock}
      />
    </section>
  )
}
