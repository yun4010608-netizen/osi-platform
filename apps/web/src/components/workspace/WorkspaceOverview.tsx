import { useEffect, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { buttonVariants } from '@/components/ui/button'
import { RunStatusBadge } from '@/components/run/RunStatusBadge'
import { ChangeChip, ChangeCounts } from '@/components/osi/ChangeCounts'
import { RunStageList } from '@/components/osi/RunStageList'
import { useRuns } from '@/hooks/useRuns'
import { useWorkspacePermissions } from '@/hooks/useWorkspacePermissions'
import { workspaceApi } from '@/services/workspace-api'
import { stateApi } from '@/services/state-api'
import { projectApi } from '@/services/project-api'
import { formatRelativeTime } from '@/lib/format'
import { hasCommitTitle, operationLabel, runStatusLabel, runTitle, triggerLabel } from '@/lib/run-display'
import type { Policy, ProjectTeamAssignment, Run, RunStatus, StateVersion, VCSTriggerSetting, Workspace } from '@/types'

interface WorkspaceOverviewProps {
  workspace: Workspace
}

/** 끝나지 않은 Run (개요 첫 카드 제목이 "진행 중인 Run" 이 된다) */
const ACTIVE: RunStatus[] = ['queued', 'pending', 'running', 'needs_confirmation', 'applying', 'policy_blocked']

/** 워크스페이스 개요: 진행 중(또는 최근) Run · Run 기록 · 실행 정책 · State · 접근 권한 */
export function WorkspaceOverview({ workspace }: WorkspaceOverviewProps) {
  const { runs, total, loading } = useRuns(workspace.id, 1, 6)
  const featured = runs[0] ?? workspace.last_run ?? null
  const history = runs.filter((r) => r.id !== featured?.id).slice(0, 5)

  return (
    <div className="flex flex-wrap items-start gap-5">
      <div className="flex min-w-0 flex-[2_1_540px] flex-col gap-5">
        {featured ? (
          <FeaturedRunCard run={featured} />
        ) : (
          <section className="rounded-card border bg-card px-[22px] py-5">
            <h2 className="text-[13px] font-semibold text-muted-foreground">최근 Run</h2>
            <p className="mt-2 text-sm text-muted-foreground">
              {loading ? 'Run 을 불러오는 중…' : '아직 실행된 Run이 없습니다.'}
            </p>
          </section>
        )}
        <section aria-labelledby="ws-history" className="overflow-hidden rounded-card border bg-card">
          <div className="flex items-center justify-between gap-2 px-5 py-4">
            <h2 id="ws-history" className="text-base font-semibold">Run 기록</h2>
            <Link to={`/workspaces/${workspace.id}?tab=runs`} className="text-[13px] text-[#1E47C2] hover:text-foreground dark:text-info">
              {loading ? '불러오는 중…' : `전체 ${total}개`}
            </Link>
          </div>
          {history.length === 0 ? (
            <p className="border-t border-line-soft px-5 py-6 text-[13px] text-muted-foreground dark:border-border">
              {loading ? '불러오는 중…' : '이전 Run 이 없습니다.'}
            </p>
          ) : (
            <ul>
              {history.map((run) => (
                <li key={run.id} className="border-t border-line-soft dark:border-border">
                  <Link
                    to={`/runs/${run.id}`}
                    className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3 text-foreground hover:bg-muted/60"
                  >
                    <span className="w-24 flex-none">
                      <RunStatusBadge status={run.status} label={runStatusLabel(run)} />
                    </span>
                    <span className="flex min-w-0 flex-[1_1_240px] flex-col">
                      <span className="truncate font-medium">{runTitle(run)}</span>
                      <span className="font-mono text-xs text-muted-foreground">
                        {run.id}
                        {hasCommitTitle(run) && ` · ${operationLabel(run)}`}
                      </span>
                    </span>
                    <ChangeCounts
                      add={run.plan_summary?.additions}
                      change={run.plan_summary?.changes}
                      destroy={run.plan_summary?.destructions}
                    />
                    <span className="w-32 flex-none text-right text-xs text-muted-foreground">
                      {triggerLabel(run)} · {formatRelativeTime(run.created_at)}
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>

      <div className="flex min-w-0 flex-[1_1_280px] flex-col gap-5">
        <RunPolicyCard workspace={workspace} />
        <StateCard workspaceId={workspace.id} />
        <AccessCard workspace={workspace} />
        <InfoCard workspace={workspace} />
      </div>
    </div>
  )
}

function FeaturedRunCard({ run }: { run: Run }) {
  const active = ACTIVE.includes(run.status)
  const summary = run.plan_summary
  const replaced = summary?.resources?.filter((r) => r.action === 'replace').length ?? 0
  const sha = run.vcs_metadata?.commit_sha?.slice(0, 7)
  const action =
    run.status === 'needs_confirmation'
      ? { label: '검토하고 승인', primary: true }
      : run.status === 'policy_blocked'
        ? { label: '정책 결과 보기', primary: false }
        : run.status === 'failed'
          ? { label: '로그 보기', primary: false }
          : { label: 'Run 보기', primary: false }

  return (
    <section aria-labelledby="ws-current" className="flex flex-col gap-[18px] rounded-card border bg-card px-[22px] py-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex flex-wrap items-center gap-2.5">
            <h2 id="ws-current" className="text-[13px] font-semibold text-muted-foreground">
              {active ? '진행 중인 Run' : '최근 Run'}
            </h2>
            <RunStatusBadge status={run.status} label={runStatusLabel(run)} />
          </div>
          <p className="text-[17px] font-semibold">{runTitle(run)}</p>
          <p className="text-[13px] text-muted-foreground">
            <span className="font-mono">{run.id}</span>{hasCommitTitle(run) && ` · ${operationLabel(run)}`} · {triggerLabel(run)}
            {sha && (
              <>
                {' · '}
                <span className="font-mono">{sha}</span>
              </>
            )}
            {' · '}
            {formatRelativeTime(run.created_at)}
          </p>
        </div>
        <Link to={`/runs/${run.id}`} className={buttonVariants({ variant: action.primary ? 'default' : 'outline' })}>
          {action.label}
        </Link>
      </div>
      <RunStageList run={run} />
      {summary && summary.additions + summary.changes + summary.destructions === 0 && (
        <p className="text-[13px] text-muted-foreground">{summary.has_output_changes ? 'Output 만 바뀝니다' : '변경 없음'}</p>
      )}
      {summary && summary.additions + summary.changes + summary.destructions > 0 && (
        <div className="flex flex-wrap gap-2">
          <ChangeChip kind="add" count={summary.additions} />
          <ChangeChip kind="change" count={summary.changes} />
          {replaced > 0 && <ChangeChip kind="replace" count={replaced} />}
          <ChangeChip kind="destroy" count={summary.destructions} />
        </div>
      )}
    </section>
  )
}

function SideCard({ id, title, aside, children }: { id: string; title: string; aside?: ReactNode; children: ReactNode }) {
  return (
    <section aria-labelledby={id} className="flex flex-col gap-3 rounded-card border bg-card px-5 py-[18px]">
      <div className="flex items-center justify-between gap-2">
        <h2 id={id} className="text-[15px] font-semibold">{title}</h2>
        {aside}
      </div>
      {children}
    </section>
  )
}

const linkClass = 'text-[13px] text-[#1E47C2] hover:text-foreground dark:text-info'
const dlClass = 'grid grid-cols-[auto_1fr] gap-x-3.5 gap-y-[9px] text-[13px]'

const AUTO_APPLY: Record<VCSTriggerSetting['auto_apply_mode'], string> = {
  disabled: '항상 승인',
  vcs: 'VCS Run 은 자동 적용',
  all: '모두 자동 적용',
}

function RunPolicyCard({ workspace }: { workspace: Workspace }) {
  const [trigger, setTrigger] = useState<VCSTriggerSetting | null>(null)
  const [policies, setPolicies] = useState<Policy[] | null>(null)
  const hasVcs = !!workspace.vcs_repo_url

  useEffect(() => {
    let cancelled = false
    if (hasVcs) {
      workspaceApi
        .getVCSTrigger(workspace.id)
        .then(({ data }) => { if (!cancelled) setTrigger(data) })
        .catch(() => { if (!cancelled) setTrigger(null) })
    }
    if (workspace.project_id) {
      projectApi
        .listEffectivePolicies(workspace.project_id)
        .then(({ data }) => { if (!cancelled) setPolicies(data.policies ?? []) })
        .catch(() => { if (!cancelled) setPolicies(null) })
    }
    return () => { cancelled = true }
  }, [workspace.id, workspace.project_id, hasVcs])

  const enabled = policies?.filter((p) => p.enabled) ?? []
  const mandatory = enabled.filter((p) => p.enforcement_level === 'mandatory').length
  const advisory = enabled.length - mandatory

  return (
    <SideCard
      id="ws-policy"
      title="실행 정책"
      aside={<Link to={`/workspaces/${workspace.id}?tab=settings`} className={linkClass}>변경</Link>}
    >
      <dl className={dlClass}>
        <dt className="text-muted-foreground">Apply</dt>
        <dd className="font-medium">
          {/* 승인 필수면 자동 적용 설정과 상관없이 승인을 기다린다 */}
          {workspace.approval_required
            ? `승인 필수 · ${Math.max(1, workspace.required_approvals ?? 1)}명`
            : (() => {
                const mode = trigger?.auto_apply_mode ?? workspace.auto_apply_mode ?? 'disabled'
                return AUTO_APPLY[mode] ?? mode
              })()}
        </dd>
        <dt className="text-muted-foreground">트리거</dt>
        <dd>
          {!hasVcs ? (
            'VCS 연결 없음 · CLI 로 실행'
          ) : trigger ? (
            trigger.trigger_enabled ? (
              <>
                {trigger.trigger_type === 'tag' ? 'Tag push' : 'Branch push'}{' '}
                {workspace.vcs_branch && <span className="font-mono">{workspace.vcs_branch}</span>}
              </>
            ) : (
              '꺼짐'
            )
          ) : (
            '—'
          )}
        </dd>
        {trigger && (
          <>
            <dt className="text-muted-foreground">경로 패턴</dt>
            <dd className="font-mono text-xs leading-relaxed">
              {trigger.file_trigger_enabled && trigger.file_trigger_patterns.length > 0
                ? trigger.file_trigger_patterns.map((p) => <span key={p} className="block">{p}</span>)
                : <span className="font-sans text-[13px]">모든 변경</span>}
            </dd>
            <dt className="text-muted-foreground">PR Plan</dt>
            <dd>{trigger.pr_trigger_enabled ? '켜짐' : '꺼짐'}</dd>
          </>
        )}
        <dt className="text-muted-foreground">적용 정책</dt>
        <dd>
          {policies === null ? (
            '—'
          ) : (
            <Link to={`/projects/${workspace.project_id}?tab=policies`} className={linkClass}>
              필수 {mandatory} · 권고 {advisory}
            </Link>
          )}
        </dd>
        <dt className="text-muted-foreground">AI 요약</dt>
        <dd>{workspace.plan_ai_summary_enabled ? '켜짐' : '꺼짐'}</dd>
      </dl>
    </SideCard>
  )
}

function StateCard({ workspaceId }: { workspaceId: string }) {
  const [latest, setLatest] = useState<StateVersion | null | undefined>(undefined)
  const [resources, setResources] = useState<number | null>(null)

  useEffect(() => {
    let cancelled = false
    workspaceApi
      .listStateVersions(workspaceId)
      .then(({ data }) => {
        if (cancelled) return
        const sorted = [...(data.versions ?? [])].sort((a, b) => b.serial - a.serial)
        setLatest(sorted[0] ?? null)
      })
      .catch(() => { if (!cancelled) setLatest(null) })
    stateApi
      .listResources(workspaceId)
      .then(({ data }) => {
        if (cancelled) return
        // 서버는 관리 리소스만 돌려준다 (데이터 소스는 빠진다)
        setResources(data.resource_count ?? (data.resources ?? []).length)
      })
      .catch(() => { if (!cancelled) setResources(null) })
    return () => { cancelled = true }
  }, [workspaceId])

  return (
    <SideCard
      id="ws-state"
      title="State"
      aside={<Link to={`/workspaces/${workspaceId}?tab=states`} className={linkClass}>버전 보기</Link>}
    >
      {latest === null && !resources ? (
        <p className="text-[13px] text-muted-foreground">아직 저장된 State 가 없습니다.</p>
      ) : (
        <dl className={dlClass}>
          <dt className="text-muted-foreground">현재 버전</dt>
          <dd className="font-mono">{latest?.serial != null ? `serial ${latest.serial}` : '—'}</dd>
          <dt className="text-muted-foreground">마지막 쓰기</dt>
          <dd>
            {latest ? (
              <>
                {formatRelativeTime(latest.created_at)}
                {latest.run_id && (
                  <>
                    {' · '}
                    <span className="font-mono">{latest.run_id}</span>
                  </>
                )}
              </>
            ) : (
              '—'
            )}
          </dd>
          <dt className="text-muted-foreground">리소스</dt>
          <dd>{resources === null ? '—' : `관리 리소스 ${resources}개`}</dd>
          <dt className="text-muted-foreground">저장소</dt>
          <dd>S3</dd>
        </dl>
      )}
    </SideCard>
  )
}

/**
 * 접근 권한: 내가 이 워크스페이스에서 할 수 있는 일과, 프로젝트에 접근을 허용한 팀.
 * 팀 접근은 게이트(들어올 수 있는지)일 뿐이고 멤버별 레벨은 팀 관리에서 준다.
 */
function AccessCard({ workspace }: { workspace: Workspace }) {
  const [teams, setTeams] = useState<ProjectTeamAssignment[] | null>(null)
  const [failed, setFailed] = useState(false)
  const projectId = workspace.project_id
  const { actions } = useWorkspacePermissions(workspace.id)

  useEffect(() => {
    if (!projectId) return
    let cancelled = false
    projectApi
      .listTeams(projectId)
      .then(({ data }) => { if (!cancelled) { setTeams(data.items ?? []); setFailed(false) } })
      .catch(() => { if (!cancelled) setFailed(true) })
    return () => { cancelled = true }
  }, [projectId])

  if (!projectId) return null
  return (
    <SideCard
      id="ws-access"
      title="접근 권한"
      aside={
        <Link to={`/projects/${projectId}?tab=teams`} className="text-xs text-muted-foreground hover:text-foreground">
          {workspace.project_name ? `${workspace.project_name}에서 상속` : '프로젝트에서 상속'}
        </Link>
      }
    >
      {actions && actions.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5 text-[13px]">
          <span className="mr-1 text-muted-foreground">내 권한</span>
          {actions.map((action) => (
            <span key={action} className="rounded bg-foreground px-2 font-mono text-xs text-background">{action}</span>
          ))}
        </div>
      )}
      {failed ? (
        <p className="text-[13px] text-muted-foreground">팀 권한을 볼 수 없습니다.</p>
      ) : teams === null ? (
        <p className="text-[13px] text-muted-foreground">불러오는 중…</p>
      ) : teams.length === 0 ? (
        <p className="text-[13px] text-muted-foreground">프로젝트에 연결된 팀이 없습니다.</p>
      ) : (
        <ul aria-label="접근을 허용한 팀" className="flex flex-col gap-2.5 text-[13px]">
          {teams.map((t) => (
            <li key={t.id} className="flex items-center justify-between gap-2">
              <span className="truncate">{t.team_name || t.team_id}</span>
              <span className="rounded bg-success-bg px-2 text-xs font-medium text-success">접근 허용</span>
            </li>
          ))}
        </ul>
      )}
    </SideCard>
  )
}

function InfoCard({ workspace }: { workspace: Workspace }) {
  return (
    <SideCard id="ws-info" title="정보">
      <dl className={dlClass}>
        <dt className="text-muted-foreground">ID</dt>
        <dd className="break-all font-mono text-xs leading-5">{workspace.id}</dd>
        <dt className="text-muted-foreground">생성</dt>
        <dd>{formatRelativeTime(workspace.created_at)}</dd>
        <dt className="text-muted-foreground">수정</dt>
        <dd>{formatRelativeTime(workspace.updated_at)}</dd>
      </dl>
    </SideCard>
  )
}
