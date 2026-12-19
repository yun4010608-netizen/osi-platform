import { useState, useCallback, useEffect, useMemo, useRef, type KeyboardEvent, type ReactNode } from 'react'
import { AlertTriangle, ArrowLeft, Check, Clock, Copy, GitBranch, Loader2, RotateCw, Search, Sparkles, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Markdown } from '@/components/ui/markdown'
import { Skeleton } from '@/components/ui/skeleton'
import { useRun } from '@/hooks/useRuns'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { runApi } from '@/services/run-api'
import { RunStatusBadge } from '@/components/run/RunStatusBadge'
import { ResourceChangeCard } from '@/components/run/ResourceChangeCard'
import { LogStream, LogText } from '@/components/run/LogStream'
import { ApprovalPanel } from '@/components/run/ApprovalPanel'
import { ConfirmDialog } from '@/components/osi/ConfirmDialog'
import { PolicyResultPanel } from '@/components/run/PolicyResultPanel'
import { formatRelativeTime } from '@/lib/format'
import { RAIL_STAGES, RUN_STATUS_META, type RailState, type RunTone } from '@/lib/run-status'
import {
  cancelledAt, flowLabel, formatElapsed, formatSeconds, hasCommitTitle, inApplyPhase, operationLabel, parsePolicyResult,
  latestDecision, runOutcome, runStages, runStatusLabel, runTitle, serverTime, triggerLabel, type StageDecision,
} from '@/lib/run-display'
import { cn } from '@/lib/utils'
import type { Run, ResourceChange, Workspace } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface RunInlineDetailProps {
  runId: string
  onBack: () => void
  onRunUpdated?: () => void
  /** 다른 Run 을 연다 (실패한 Run 에서 다시 Plan 을 시작한 뒤) */
  onOpenRun?: (runId: string) => void
  /** 실행 환경 카드에 쓸 워크스페이스 (엔진 버전 · AWS 역할) */
  workspace?: Workspace
}

const ACTION_ORDER: Record<ResourceChange['action'], number> = {
  create: 0, update: 1, delete: 2, replace: 3, 'no-op': 4,
}

type PhaseStatus = 'completed' | 'failed' | 'running' | 'pending' | 'idle'

/** Apply 단계 상태 (예전 2-Run 모델이면 apply Run 상태를 쓴다) */
function applyPhase(run: Run, applyRun: Run | null): PhaseStatus {
  if (run.operation === 'plan' || run.operation === 'destroy') {
    if (run.status === 'needs_confirmation') return 'pending'
    if (run.status === 'applying') return 'running'
    if (run.status === 'running' && run.plan_output) return 'running'
    if (run.status === 'completed' && run.apply_output) return 'completed'
    if (run.status === 'failed' && run.apply_output) return 'failed'
    if (applyRun) {
      if (applyRun.status === 'queued') return 'pending'
      if (applyRun.status === 'running') return 'running'
      if (applyRun.status === 'completed') return 'completed'
      if (applyRun.status === 'failed') return 'failed'
    }
    return 'idle'
  }
  if (run.status === 'running' && run.operation === 'apply') return 'running'
  if (run.status === 'completed') return 'completed'
  if (run.status === 'failed') return 'failed'
  return 'idle'
}

function CopyButton({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <button
      type="button"
      onClick={() => {
        navigator.clipboard?.writeText(text)
        setCopied(true)
        setTimeout(() => setCopied(false), 1500)
      }}
      className="ml-1 inline-flex items-center gap-1 align-middle text-muted-foreground hover:text-foreground"
      aria-label={label}
    >
      {copied ? <Check className="h-3 w-3 text-success" /> : <Copy className="h-3 w-3" />}
      {copied && <span className="text-xs text-success">복사됨</span>}
    </button>
  )
}

const STAGE_TONE: Record<RunTone, { card: string; dot: string; text: string }> = {
  neutral: { card: 'bg-neutral-bg ring-neutral-dot', dot: 'bg-neutral text-white', text: 'text-neutral' },
  info: { card: 'bg-info-bg ring-info/50', dot: 'bg-info text-white', text: 'text-info' },
  warning: { card: 'bg-warning-bg ring-[#E7A55A]', dot: 'bg-warning-dot text-white', text: 'text-warning' },
  success: { card: 'bg-success-bg ring-success/50', dot: 'bg-success text-white', text: 'text-success' },
  policy: { card: 'bg-policy-bg ring-policy/50', dot: 'bg-policy text-white', text: 'text-policy' },
  danger: { card: 'bg-danger-bg ring-danger-line', dot: 'bg-danger text-white', text: 'text-danger' },
  muted: { card: 'bg-neutral-bg ring-neutral-dot', dot: 'bg-neutral-dot text-white', text: 'text-neutral' },
}

/** 진행 중이거나 사람을 기다리는 지금 단계 (지금 볼 곳이라 라임으로 둔다) */
const SIGNAL_STAGE = {
  card: 'bg-signal-bg ring-signal-edge dark:bg-signal-bg-dark dark:ring-signal-edge-dark',
  dot: 'bg-signal text-ink',
  text: 'text-foreground',
}
const LIVE_STATUSES = ['queued', 'pending', 'running', 'applying', 'needs_confirmation']
const TERMINAL_STATUSES = ['completed', 'failed', 'cancelled']


/** 단계 카드에 적을 설명. 단계별 시각(plan 끝·apply 시작)이 없는 옛 Run 은 알 수 있는 것만 쓴다. */
function stageDetail(run: Run, states: RailState[], now: number, decision?: StageDecision | null): ReactNode[] {
  const started = run.started_at ? serverTime(run.started_at) : null
  const ended = run.completed_at ? serverTime(run.completed_at) : null
  const planEnded = run.plan_finished_at ? serverTime(run.plan_finished_at) : null
  const applyStarted = run.apply_started_at ? serverTime(run.apply_started_at) : null
  const planOnly = run.operation !== 'apply' && !inApplyPhase(run)
  const summary = run.plan_summary
  const changed = summary ? summary.additions + summary.changes + summary.destructions : null
  const policy = parsePolicyResult(run.policy_result)
  const violations = policy?.violations ?? []
  const mandatory = violations.filter((v) => v.enforcement_level === 'mandatory').length
  const advisory = violations.length - mandatory
  const passed = policy ? Math.max(policy.evaluated - violations.length, 0) : null
  const failed = run.status === 'failed'
  const cancelled = run.status === 'cancelled'
  const terminal = TERMINAL_STATUSES.includes(run.status)
  const mono = (text: string) => <span className="font-mono">{text}</span>
  const by = (d: StageDecision) => (
    <>
      {d.who}
      {d.at ? ` · ${formatRelativeTime(d.at)}` : ''}
    </>
  )

  return states.map((state, i) => {
    // 끝난 Run 의 뒤 단계: 변경 없이 끝난 Plan 은 필요 없었고, 실패·취소는 가지 못했다
    if (state === 'pending' && terminal) return run.status === 'completed' ? '필요 없음' : '실행 안 됨'
    switch (i) {
      case 0:
        if (state === 'current') return cancelled ? '큐에서 취소됨' : '큐에서 기다리는 중'
        return started != null ? <>큐 대기 {mono(formatSeconds((started - serverTime(run.created_at)) / 1000))}</> : '완료'
      case 1: {
        if (state === 'pending') return '—'
        if (state === 'current' && failed) return '여기서 실패'
        if (state === 'current' && cancelled) return 'Plan 중 취소됨'
        if (state === 'current') return started != null ? <>진행 중 · {mono(formatSeconds((now - started) / 1000))}</> : '진행 중'
        const what = changed == null ? null : changed === 0 ? '변경 없음' : `리소스 ${changed}개 변경`
        const planEnd = planEnded ?? (planOnly ? ended : null)
        if (started != null && planEnd != null) {
          return <>{mono(formatSeconds((planEnd - started) / 1000))}{what ? ` · ${what}` : ''}</>
        }
        return what ?? '완료'
      }
      case 2: {
        if (state === 'pending') return '—'
        const status = run.policy_status ?? 'none'
        if (status === 'none') return '검사 없음'
        if (status === 'error') return '검사 오류'
        if (status === 'blocked') return `필수 위반 ${mandatory || violations.length}`
        const parts = [passed != null ? `통과 ${passed}` : '통과']
        if (advisory > 0) parts.push(`권고 경고 ${advisory}`)
        return parts.join(' · ')
      }
      case 3:
        if (state === 'pending') return '—'
        if (state === 'current') {
          if (cancelled) return decision?.kind === 'rejected' ? <>폐기 · {by(decision)}</> : '폐기됨'
          const waitingSince = planEnded ?? ended
          return waitingSince != null ? `${formatElapsed(now - waitingSince)}째 대기` : '승인 필요'
        }
        if (decision?.kind === 'approved') return <>승인 · {by(decision)}</>
        return planEnded != null && applyStarted != null
          ? <>승인됨 · 대기 {mono(formatSeconds((applyStarted - planEnded) / 1000))}</>
          : '승인됨'
      default:
        if (state === 'pending') return run.operation === 'apply' ? '대기' : '승인하면 이 Plan 그대로 적용'
        if (state === 'current') {
          if (failed) return '여기서 실패'
          if (cancelled) return '적용 중 취소됨'
          return applyStarted != null ? <>적용 중 · {mono(formatSeconds((now - applyStarted) / 1000))}</> : '적용 중'
        }
        return applyStarted != null && ended != null ? mono(formatSeconds((ended - applyStarted) / 1000)) : '완료'
    }
  })
}

function StageCards({ run, now, decision }: { run: Run; now: number; decision?: StageDecision | null }) {
  const tone = LIVE_STATUSES.includes(run.status) ? SIGNAL_STAGE : STAGE_TONE[RUN_STATUS_META[run.status]?.tone ?? 'neutral']
  const states = runStages(run)
  const details = stageDetail(run, states, now, decision)
  const names = RAIL_STAGES.map((s) => (s === '정책' ? '정책 검사' : s))

  return (
    <ol aria-label="Run 단계" className="grid grid-cols-[repeat(auto-fit,minmax(min(150px,100%),1fr))] gap-2">
      {names.map((name, i) => {
        const state = states[i]
        return (
          <li
            key={name}
            aria-current={state === 'current' ? 'step' : undefined}
            className={cn(
              'flex flex-col gap-2 rounded-inner px-3.5 py-3',
              state === 'done' && 'bg-muted',
              state === 'current' && cn('ring-[1.5px] ring-inset', tone.card),
              state === 'pending' && 'border border-dashed border-[#C9CFD8] dark:border-rail-line',
            )}
          >
            <span className="flex items-center gap-2">
              {state === 'done' && (
                <span className="flex h-5 w-5 items-center justify-center rounded-full bg-foreground text-signal dark:bg-rail-chip">
                  <Check className="h-[11px] w-[11px]" strokeWidth={3.2} aria-hidden="true" />
                </span>
              )}
              {state === 'current' && (
                <span className={cn('flex h-5 w-5 items-center justify-center rounded-full', tone.dot)}>
                  <Clock className="h-3 w-3" strokeWidth={2.6} aria-hidden="true" />
                </span>
              )}
              {state === 'pending' && <span className="h-5 w-5 rounded-full border-[1.5px] border-[#B8BFCA]" aria-hidden="true" />}
              <span className={cn('font-semibold', state === 'current' && tone.text, state === 'pending' && 'text-ink-2 dark:text-muted-foreground')}>
                {name}
              </span>
              <span className="sr-only">{state === 'done' ? '(끝남)' : state === 'current' ? '(지금 단계)' : '(남음)'}</span>
            </span>
            <span className={cn('text-xs', state === 'current' ? tone.text : 'text-muted-foreground')}>{details[i]}</span>
          </li>
        )
      })}
    </ol>
  )
}

/** 로그 끝의 비어 있지 않은 줄 몇 개 */
function lastLines(text: string | null | undefined, count = 6): string[] {
  if (!text) return []
  return text.split('___PLAN_JSON_START___')[0].split('\n').map((l) => l.trimEnd()).filter(Boolean).slice(-count)
}

/** 실패한 Run: 어느 단계에서 실패했는지, 이유(없으면 없다고), 마지막 로그, 다음 행동 */
function FailureCard({ run, onReplan, canReplan }: { run: Run; onReplan: () => Promise<void>; canReplan: boolean }) {
  const inApply = inApplyPhase(run)
  const stage = inApply ? (run.operation === 'destroy' ? 'Destroy' : 'Apply') : run.operation === 'destroy' ? 'Destroy Plan' : 'Plan'
  const [tail, setTail] = useState<string[]>(() => lastLines(inApply ? run.apply_output : run.plan_output))
  const [replanning, setReplanning] = useState(false)
  const [error, setError] = useState<string | null>(null)

  // 저장된 출력이 없으면(러너가 중간에 끝남) 실행 로그에서 마지막 줄을 가져온다
  useEffect(() => {
    if (tail.length > 0) return
    let alive = true
    runApi
      .getLogs(run.id)
      .then(({ data }) => {
        if (alive) setTail(lastLines(data.logs ?? [data.stdout, data.stderr].filter(Boolean).join('\n')))
      })
      .catch(() => {})
    return () => {
      alive = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [run.id])

  const replan = async () => {
    setReplanning(true)
    setError(null)
    try {
      await onReplan()
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, 'Plan 을 시작하지 못했습니다.'))
    } finally {
      setReplanning(false)
    }
  }

  return (
    <section aria-labelledby="run-failure" className="flex flex-col gap-3 rounded-card border border-danger-line bg-card px-5 py-[18px] dark:border-danger/60">
      <h2 id="run-failure" className="flex items-center gap-2 text-base font-semibold text-danger">
        <AlertTriangle className="h-4 w-4" strokeWidth={2} aria-hidden="true" />
        {stage} 단계에서 실패했습니다
      </h2>
      <p className="text-[13.5px] text-ink-2 dark:text-foreground">
        {run.error_message?.trim() ||
          '러너가 실패 이유를 남기지 않고 끝났습니다. 아래 마지막 로그가 끊긴 곳까지가 남은 기록입니다.'}
      </p>
      {tail.length > 0 && (
        <div className="flex flex-col gap-1">
          <h3 className="text-xs font-medium text-muted-foreground">마지막 로그</h3>
          <pre className="overflow-x-auto rounded-lg bg-[#0B0E12] px-3.5 py-2.5 font-mono text-[12px] leading-5 text-[#C9CED6]">
            {tail.join('\n')}
          </pre>
        </div>
      )}
      <p className="text-[12.5px] text-muted-foreground">
        {inApply
          ? 'Apply 가 중간에 멈췄을 수 있습니다. 다시 Plan 을 돌려 지금 인프라와 코드의 차이를 확인하세요.'
          : 'Plan 이 끝나지 않아 바뀐 것은 없습니다.'}
      </p>
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      <div className="flex flex-wrap gap-2">
        {canReplan && (
          <Button size="sm" onClick={replan} disabled={replanning}>
            <RotateCw className="h-3.5 w-3.5" aria-hidden="true" />
            {replanning ? 'Plan 시작 중...' : '다시 Plan'}
          </Button>
        )}
        <Button size="sm" variant="outline" asChild>
          <a href="#run-log">전체 로그 보기</a>
        </Button>
      </div>
    </section>
  )
}

type ChangeFilter = ResourceChange['action'] | 'all'

const FILTER_CHIPS: { key: Exclude<ChangeFilter, 'all' | 'no-op'>; sign: string; label: string; className: string }[] = [
  { key: 'create', sign: '+', label: '추가', className: 'text-success' },
  { key: 'update', sign: '~', label: '변경', className: 'text-warning' },
  { key: 'delete', sign: '−', label: '삭제', className: 'text-danger' },
  { key: 'replace', sign: '±', label: '교체', className: 'text-danger' },
]

/** 리소스 변경: 유형 필터 · 주소 필터 · 접이식 속성 비교 */
function ChangesSection({ run }: { run: Run }) {
  const summary = run.plan_summary
  const [filter, setFilter] = useState<ChangeFilter>('all')
  const [search, setSearch] = useState('')

  const resources = useMemo(
    () => [...(summary?.resources ?? [])].sort((a, b) => ACTION_ORDER[a.action] - ACTION_ORDER[b.action]),
    [summary?.resources],
  )
  const keyword = search.trim().toLowerCase()
  const shown = resources.filter(
    (r) => (filter === 'all' || r.action === filter) && (!keyword || r.address.toLowerCase().includes(keyword)),
  )
  const total = summary ? summary.additions + summary.changes + summary.destructions : 0

  return (
    <section aria-labelledby="run-changes" className="overflow-hidden rounded-card border bg-card">
      <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
        <h2 id="run-changes" className="text-base font-semibold">
          리소스 변경 <span className="font-medium text-muted-foreground">{resources.length || total}</span>
        </h2>
        {resources.length > 0 && (
          <div role="group" aria-label="변경 유형 필터" className="flex flex-wrap gap-1.5">
            <button
              type="button"
              aria-pressed={filter === 'all'}
              onClick={() => setFilter('all')}
              className={cn(
                'h-8 rounded-full border px-[11px] text-[12.5px] font-medium',
                filter === 'all' ? 'border-foreground bg-foreground text-background' : 'border-input bg-card hover:bg-muted',
              )}
            >
              전체
            </button>
            {FILTER_CHIPS.map((chip) => {
              const count = resources.filter((r) => r.action === chip.key).length
              if (count === 0) return null
              const pressed = filter === chip.key
              return (
                <button
                  key={chip.key}
                  type="button"
                  aria-pressed={pressed}
                  aria-label={`${chip.label} ${count}`}
                  onClick={() => setFilter(pressed ? 'all' : chip.key)}
                  className={cn(
                    'h-8 rounded-full border px-[11px] font-mono text-[12.5px] font-semibold',
                    pressed ? 'border-foreground bg-foreground text-background' : cn('border-input bg-card hover:bg-muted', chip.className),
                  )}
                >
                  {chip.sign}
                  {count}
                </button>
              )
            })}
          </div>
        )}
      </div>

      {resources.length > 8 && (
        <div className="px-5 pb-3">
          <label className="flex h-9 items-center gap-2 rounded-lg border border-input bg-card px-3 text-muted-foreground">
            <Search className="h-4 w-4" strokeWidth={1.8} aria-hidden="true" />
            <input
              type="search"
              aria-label="리소스 주소로 필터"
              placeholder="리소스 주소로 필터"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="min-w-0 flex-1 border-0 bg-transparent text-[13px] text-foreground outline-none"
            />
          </label>
        </div>
      )}

      {!summary ? (
        <p className="border-t border-line-soft px-5 py-4 text-[13px] text-muted-foreground dark:border-border">
          Plan 상세 정보를 가져올 수 없습니다. 로그를 확인하세요.
        </p>
      ) : total === 0 && resources.length === 0 ? (
        <p className="border-t border-line-soft px-5 py-4 text-[13px] text-muted-foreground dark:border-border">
          {summary.has_output_changes
            ? '리소스 변경은 없지만 Output 값이 변경됩니다.'
            : '변경 사항이 없습니다. 인프라가 현재 구성과 일치합니다.'}
        </p>
      ) : (
        <div>
          {shown.map((change) => (
            <div key={change.address} className="border-t border-line-soft dark:border-border">
              <ResourceChangeCard change={change} defaultOpen={change.action === 'replace'} />
            </div>
          ))}
          {resources.length > 0 && shown.length === 0 && (
            <p className="border-t border-line-soft px-5 py-4 text-[13px] text-muted-foreground dark:border-border">
              조건에 맞는 리소스가 없습니다.
            </p>
          )}
        </div>
      )}
    </section>
  )
}

/** 드리프트: Plan 의 refresh 가 찾은, 마지막으로 저장된 state 와 실제 리소스의 차이 (plan JSON 의 resource_drift) */
export function DriftSection({ run }: { run: Run }) {
  const drift = run.plan_summary?.drift ?? []
  if (drift.length === 0) return null
  const planned = new Set((run.plan_summary?.resources ?? []).map((r) => r.address))

  return (
    <section aria-labelledby="run-drift" className="overflow-hidden rounded-card border bg-card">
      <div className="px-5 py-4">
        <h2 id="run-drift" className="text-base font-semibold">
          드리프트 <span className="font-medium text-muted-foreground">{drift.length}</span>
        </h2>
        <p className="mt-1 text-[13px] text-muted-foreground">
          마지막으로 저장된 state 와 실제 리소스가 다릅니다. OpenTofu 밖(콘솔, 다른 도구)에서 바뀌었습니다.
        </p>
      </div>
      {drift.map((change) => (
        <div key={change.address} className="border-t border-line-soft dark:border-border">
          <ResourceChangeCard change={change} drift note={planned.has(change.address) ? '리소스 변경에도 있음' : undefined} />
        </div>
      ))}
    </section>
  )
}

type LogTab = 'plan' | 'apply'

/** 실행 로그: Plan · Apply 탭. 두 탭을 모두 붙여 두고 숨기기만 해서, 탭을 바꿔도 스트림이 끊기지 않는다. */
function LogPanel({ run, applyRun, apply }: { run: Run; applyRun: Run | null; apply: PhaseStatus }) {
  const applyStarted = apply === 'running' || apply === 'completed' || apply === 'failed'
  const [chosen, setChosen] = useState<LogTab | null>(null)
  const [expanded, setExpanded] = useState(false)
  const [downloading, setDownloading] = useState(false)
  const [downloadError, setDownloadError] = useState<string | null>(null)
  const tab: LogTab = chosen ?? (applyStarted ? 'apply' : 'plan')
  const tabsRef = useRef<Record<LogTab, HTMLButtonElement | null>>({ plan: null, apply: null })
  const applyEnabled = apply !== 'idle'
  const planVerb = run.operation === 'destroy' ? 'Destroy Plan' : 'Plan'
  const applyVerb = run.operation === 'destroy' ? 'Destroy' : 'Apply'

  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    if (!applyEnabled) return
    if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
      e.preventDefault()
      const next: LogTab = tab === 'plan' ? 'apply' : 'plan'
      setChosen(next)
      tabsRef.current[next]?.focus()
    }
  }

  const handleDownload = async () => {
    setDownloading(true)
    setDownloadError(null)
    try {
      let text = ''
      if (tab === 'apply' && run.apply_output) {
        text = run.apply_output
      } else if (tab === 'plan' && run.plan_output) {
        text = run.plan_output.split('___PLAN_JSON_START___')[0].trimEnd()
      } else {
        const { data } = await runApi.getLogs(tab === 'apply' && applyRun ? applyRun.id : run.id)
        text = data.logs ?? [data.stdout, data.stderr].filter(Boolean).join('\n')
      }
      const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }))
      const a = document.createElement('a')
      a.href = url
      a.download = `${run.id}-${tab}.log`
      a.click()
      URL.revokeObjectURL(url)
    } catch (e: unknown) {
      setDownloadError(getApiErrorMessage(e, '로그 원문을 받지 못했습니다. 화면의 로그는 그대로입니다.'))
    } finally {
      setDownloading(false)
    }
  }

  // Plan 로그: Apply 가 시작됐으면 plan_output 을 그대로 보여 준다 (REST 재조회 시 Apply 로그가 섞이는 것 방지)
  const planStatic =
    (run.status === 'applying' || run.status === 'completed' || (run.status === 'running' && !!run.plan_output)) && run.plan_output
      ? run.plan_output.split('___PLAN_JSON_START___')[0].trimEnd()
      : null
  const singleRun = !run.apply_run_id

  const tabClass = (active: boolean) =>
    cn(
      'h-[30px] rounded-md px-2.5 text-[12.5px] transition-colors disabled:cursor-not-allowed',
      active ? 'bg-rail-active text-white' : 'text-rail-label hover:text-white disabled:hover:text-rail-label',
    )

  return (
    <section aria-labelledby="run-log" className="overflow-hidden rounded-card border border-rail-active bg-[#0B0E12] text-[#C9CED6]">
      <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-rail-active py-2.5 pl-[18px] pr-3.5">
        <div className="flex items-center gap-3.5">
          <h2 id="run-log" className="text-sm font-semibold text-white">실행 로그</h2>
          <div role="tablist" aria-label="로그 단계" className="flex gap-1">
            <button
              ref={(el) => { tabsRef.current.plan = el }}
              type="button"
              role="tab"
              id="run-log-tab-plan"
              aria-selected={tab === 'plan'}
              aria-controls="run-log-panel-plan"
              tabIndex={tab === 'plan' ? 0 : -1}
              onClick={() => setChosen('plan')}
              onKeyDown={onKeyDown}
              className={tabClass(tab === 'plan')}
            >
              {planVerb}
            </button>
            <button
              ref={(el) => { tabsRef.current.apply = el }}
              type="button"
              role="tab"
              id="run-log-tab-apply"
              aria-selected={tab === 'apply'}
              aria-controls="run-log-panel-apply"
              tabIndex={tab === 'apply' ? 0 : -1}
              disabled={!applyEnabled}
              onClick={() => setChosen('apply')}
              onKeyDown={onKeyDown}
              className={tabClass(tab === 'apply')}
            >
              {applyVerb}
            </button>
          </div>
        </div>
        <div className="flex gap-1.5">
          <button
            type="button"
            onClick={handleDownload}
            disabled={downloading}
            className="h-8 rounded-md border border-rail-chip px-2.5 text-[12.5px] hover:bg-rail-active disabled:opacity-60"
          >
            {downloading ? '받는 중…' : '원문 다운로드'}
          </button>
          <button
            type="button"
            aria-pressed={expanded}
            onClick={() => setExpanded(!expanded)}
            className="h-8 rounded-md border border-rail-chip px-2.5 text-[12.5px] hover:bg-rail-active"
          >
            {expanded ? '줄여 보기' : '크게 보기'}
          </button>
        </div>
      </div>
      {downloadError && (
        <p role="alert" className="border-b border-rail-active px-[18px] py-2 text-[12.5px] text-[#F2B8B5]">
          {downloadError}
        </p>
      )}

      <div role="tabpanel" id="run-log-panel-plan" aria-labelledby="run-log-tab-plan" hidden={tab !== 'plan'}>
        {planStatic != null ? (
          <LogText text={planStatic} expanded={expanded} />
        ) : (
          <LogStream runId={run.id} status={run.status === 'applying' ? 'needs_confirmation' : run.status} expanded={expanded} />
        )}
      </div>

      <div role="tabpanel" id="run-log-panel-apply" aria-labelledby="run-log-tab-apply" hidden={tab !== 'apply'}>
        {singleRun ? (
          <>
            {(run.status === 'applying' || (run.status === 'running' && run.plan_output)) && (
              <LogStream runId={run.id} status="applying" phase="apply" expanded={expanded} />
            )}
            {(run.status === 'completed' || run.status === 'failed') && run.apply_output && (
              <LogText text={run.apply_output} expanded={expanded} />
            )}
            {apply === 'pending' && (
              <p className="px-[18px] py-4 text-[13px] text-rail-dim">승인하면 {applyVerb} 로그가 여기에 나옵니다.</p>
            )}
          </>
        ) : (
          <>
            {applyRun && (applyRun.status === 'running' || applyRun.status === 'completed' || applyRun.status === 'failed') && (
              <LogStream runId={applyRun.id} status={applyRun.status} expanded={expanded} />
            )}
            {applyRun?.status === 'queued' && (
              <p className="flex items-center gap-2 px-[18px] py-4 text-[13px] text-rail-dim">
                <Clock className="h-4 w-4" aria-hidden="true" />
                {applyVerb} 대기 중...
              </p>
            )}
          </>
        )}
      </div>
    </section>
  )
}

function AiSummaryCard({ run }: { run: Run }) {
  const status = run.plan_ai_summary_status
  if (!status || !['pending', 'ok', 'error'].includes(status)) return null
  return (
    <section aria-labelledby="run-ai" className="flex flex-col gap-2.5 rounded-card border bg-card px-5 py-[18px]">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="run-ai" className="flex items-center gap-2 text-[15px] font-semibold">
          <Sparkles className="h-4 w-4 text-info" strokeWidth={1.8} aria-hidden="true" />
          AI Plan 요약
        </h2>
        <span className="text-xs text-muted-foreground">
          {run.plan_ai_summary_generated_at ? `${formatRelativeTime(run.plan_ai_summary_generated_at)} 생성 · ` : ''}
          참고용, 판단은 아래 변경 내역 기준
        </span>
      </div>
      {status === 'pending' && (
        <p className="flex items-center gap-2 text-[13px] text-muted-foreground">
          <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
          요약 생성 중...
        </p>
      )}
      {status === 'error' && <p className="text-[13px] text-muted-foreground">요약을 생성하지 못했습니다.</p>}
      {status === 'ok' && run.plan_ai_summary && (
        <>
          <div className="leading-[1.7] text-ink-2 dark:text-foreground">
            <Markdown>{run.plan_ai_summary}</Markdown>
          </div>
          <p className="text-xs text-muted-foreground">
            AI가 생성한 요약이며 부정확할 수 있습니다. 승인 전 실제 plan을 확인하세요.
            {run.plan_ai_summary_model ? ` · ${run.plan_ai_summary_model}` : ''}
          </p>
        </>
      )}
    </section>
  )
}

function EnvCard({ run, workspace }: { run: Run; workspace?: Workspace }) {
  const meta = run.vcs_metadata
  const commitDate = meta?.commit_date
    ? new Date(meta.commit_date).toISOString().replace('T', ' ').replace(/\.\d+Z$/, ' UTC')
    : null
  const role = workspace?.oidc_role_arn?.replace(/^arn:aws:iam::\d+:/, '')
  return (
    <section aria-labelledby="run-env" className="flex flex-col gap-3 rounded-card border bg-card px-5 py-[18px]">
      <h2 id="run-env" className="text-[15px] font-semibold">실행 환경</h2>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3.5 gap-y-[9px] text-[13px]">
        <dt className="text-muted-foreground">Run ID</dt>
        <dd className="break-all font-mono text-xs leading-5">
          {run.id}
          <CopyButton text={run.id} label="Run ID 복사" />
        </dd>
        <dt className="text-muted-foreground">작업</dt>
        <dd>{operationLabel(run)}</dd>
        <dt className="text-muted-foreground">실행자</dt>
        <dd>{meta?.sender_username || run.triggered_by}</dd>
        {workspace?.opentofu_version && (
          <>
            <dt className="text-muted-foreground">엔진</dt>
            <dd className="font-mono">OpenTofu {workspace.opentofu_version}</dd>
          </>
        )}
        <dt className="text-muted-foreground">러너</dt>
        <dd>Kubernetes Pod</dd>
        {role && (
          <>
            <dt className="text-muted-foreground">AWS 인증</dt>
            <dd className="break-all">
              OIDC 웹 아이덴티티 · <span className="font-mono text-xs">{role}</span>
            </dd>
          </>
        )}
        {meta?.commit_sha && (
          <>
            <dt className="text-muted-foreground">커밋</dt>
            <dd className="font-mono text-xs leading-5">
              {meta.commit_sha.slice(0, 7)}
              <CopyButton text={meta.commit_sha} label="커밋 SHA 복사" />
            </dd>
          </>
        )}
        {commitDate && (
          <>
            <dt className="text-muted-foreground">커밋 시각</dt>
            <dd>{commitDate}</dd>
          </>
        )}
        {meta?.source_branch && (
          <>
            <dt className="text-muted-foreground">브랜치</dt>
            <dd className="font-mono text-xs leading-5">{meta.source_branch}</dd>
          </>
        )}
        <dt className="text-muted-foreground">만든 시각</dt>
        <dd>{formatRelativeTime(run.created_at)}</dd>
        {run.duration_seconds != null && (
          <>
            <dt className="text-muted-foreground">소요</dt>
            <dd className="font-mono">{formatSeconds(run.duration_seconds)}</dd>
          </>
        )}
      </dl>
    </section>
  )
}

const ACTIVE_STATUSES = ['running', 'queued', 'pending', 'applying']
/** 취소할 수 있는 상태 (예전과 같다) */
const CANCELLABLE = ['running', 'queued', 'applying']

/** 워크스페이스 안 Run 상세: 머리 · 5단계 · AI 요약 · 리소스 변경 · 실행 로그 · 승인 · 정책 · 실행 환경 */
export function RunInlineDetail({ runId, onBack, onRunUpdated, onOpenRun, workspace }: RunInlineDetailProps) {
  const { run, loading, error, refetch } = useRun(runId)
  const { hasPermission } = useOsiAuth()
  const [cancelling, setCancelling] = useState(false)
  const [confirmCancel, setConfirmCancel] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)
  const [decision, setDecision] = useState<StageDecision | null>(null)
  const [applyRun, setApplyRun] = useState<Run | null>(null)
  const [now, setNow] = useState(() => Date.now())

  // 경과 시간 표시를 30초마다 갱신
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 30_000)
    return () => clearInterval(timer)
  }, [])

  // 하위 호환: apply_run_id가 있는 경우 (기존 2-Run 모델) 별도 apply Run 조회
  useEffect(() => {
    if (!run) return
    if (!run.apply_run_id || run.apply_run_id === 'undefined') {
      setApplyRun(null)
      return
    }
    runApi.get(run.apply_run_id).then(({ data }) => {
      setApplyRun(data)
    }).catch(() => setApplyRun(null))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [run?.id, run?.apply_run_id])

  // 하위 호환: apply Run이 terminal 상태가 아니면 폴링
  useEffect(() => {
    if (!applyRun) return
    const terminal = applyRun.status === 'completed' || applyRun.status === 'failed' || applyRun.status === 'cancelled'
    if (terminal) return
    const interval = setInterval(() => {
      if (!run?.apply_run_id) return
      runApi.get(run.apply_run_id).then(({ data }) => setApplyRun(data)).catch(() => {})
    }, 3000)
    return () => clearInterval(interval)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [applyRun?.status, run?.apply_run_id])

  // 단일 Run 모델: applying 상태일 때 폴링 (terminal 상태까지)
  useEffect(() => {
    if (!run) return
    if (run.status !== 'applying') return
    const interval = setInterval(() => { refetch() }, 3000)
    return () => clearInterval(interval)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [run?.status])

  // 승인 단계를 지났거나 그 단계에서 폐기된 Run: 누가 언제 결정했는지 (서버가 기록한 승인·폐기)
  const decided =
    !!run && run.status !== 'needs_confirmation' && run.operation !== 'apply' &&
    (inApplyPhase(run) || (run.status === 'cancelled' && cancelledAt(run) === 3))
  useEffect(() => {
    if (!run || !decided) {
      setDecision(null)
      return
    }
    let alive = true
    runApi
      .approvals(run.id)
      .then(({ data }) => {
        if (alive) setDecision(latestDecision(data.approvals ?? []))
      })
      .catch(() => {
        if (alive) setDecision(null)
      })
    return () => {
      alive = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [run?.id, run?.status, decided])

  const handleCancel = useCallback(async () => {
    if (!run) return
    setCancelling(true)
    setActionError(null)
    try {
      await runApi.cancel(run.id)
      refetch()
      onRunUpdated?.()
    } catch (e: unknown) {
      setActionError(getApiErrorMessage(e, 'Run 을 취소하지 못했습니다.'))
    } finally {
      setConfirmCancel(false)
      setCancelling(false)
    }
  }, [run, refetch, onRunUpdated])

  const handleReplan = useCallback(async () => {
    if (!run) return
    const { data } = await runApi.create({
      workspace_id: run.workspace_id,
      operation: run.operation === 'destroy' ? 'destroy' : 'plan',
    })
    onRunUpdated?.()
    if (data?.id) onOpenRun?.(data.id)
  }, [run, onRunUpdated, onOpenRun])

  const backButton = (
    <Button variant="ghost" size="sm" onClick={onBack} className="-ml-2 self-start text-muted-foreground">
      <ArrowLeft className="h-4 w-4" />
      Run 목록
    </Button>
  )

  if (loading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-64" />
        <Skeleton className="h-4 w-48" />
        <Skeleton className="h-64 w-full" />
      </div>
    )
  }

  if (error || !run) {
    return (
      <div className="flex flex-col gap-3">
        {backButton}
        <p className="text-sm text-destructive">{error || 'Run을 찾을 수 없습니다.'}</p>
      </div>
    )
  }

  const apply = applyPhase(run, applyRun)
  // 변경 목록은 Plan 이 끝난 Run 만 (Plan 에서 실패한 Run 은 변경이 없어서가 아니라 모르는 것이다)
  const planDone =
    run.status === 'completed' || run.status === 'needs_confirmation' || run.status === 'applying' ||
    (run.status === 'failed' && inApplyPhase(run))
  const active = ACTIVE_STATUSES.includes(run.status)
  const started = run.started_at ? serverTime(run.started_at) : null
  const ended = run.completed_at ? serverTime(run.completed_at) : null
  const meta = run.vcs_metadata
  const branch = meta?.source_branch
  const sha = meta?.commit_sha?.slice(0, 7)

  return (
    <div className="flex flex-col gap-5">
      {backButton}

      <section className="flex flex-col gap-[22px] rounded-card border bg-card px-[22px] py-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex min-w-0 flex-col gap-2">
            <div className="flex flex-wrap items-center gap-2.5">
              <RunStatusBadge status={run.status} label={runStatusLabel(run)} className="px-2.5 py-[3px] text-[13px]" />
              {/* 제목이 커밋 메시지면 결과를, 결과가 제목이면 흐름을 옆에 적는다 */}
              <span className="text-[13px] text-muted-foreground">{hasCommitTitle(run) ? runOutcome(run) : flowLabel(run)}</span>
            </div>
            <h2 className="text-2xl font-semibold leading-snug tracking-[-0.015em]">{runTitle(run)}</h2>
            <div className="flex flex-wrap items-center gap-x-[18px] gap-y-1.5 text-[13px] text-muted-foreground">
              <span className="font-mono">{run.id}</span>
              <span>{triggerLabel(run)}</span>
              {(branch || sha) && (
                <span className="inline-flex items-center gap-1.5 font-mono">
                  <GitBranch className="h-3.5 w-3.5" strokeWidth={1.8} aria-hidden="true" />
                  {branch}
                  {branch && sha && ' @ '}
                  {sha}
                </span>
              )}
              {started != null && (
                <span>
                  시작 {new Date(started).toLocaleTimeString('ko-KR', { hour12: false })}
                  {active
                    ? ` · 경과 ${formatElapsed(now - started)}`
                    : ended != null
                      ? ` · 소요 ${formatSeconds((ended - started) / 1000)}`
                      : ''}
                </span>
              )}
            </div>
          </div>
          {CANCELLABLE.includes(run.status) && (
            <div className="flex flex-col items-end gap-1.5">
              {/* Apply 가 이미 리소스를 바꾸는 중이면 한 번 더 묻는다 (일부만 적용된 채로 남을 수 있다) */}
              <Button
                variant="outline"
                onClick={() => (inApplyPhase(run) ? setConfirmCancel(true) : handleCancel())}
                disabled={cancelling}
              >
                <X className="h-4 w-4" />
                {cancelling ? '취소 중...' : 'Run 취소'}
              </Button>
              {actionError && <p role="alert" className="text-[13px] text-danger">{actionError}</p>}
            </div>
          )}
        </div>
        <StageCards run={run} now={now} decision={decision} />
      </section>

      <ConfirmDialog
        open={confirmCancel}
        onOpenChange={setConfirmCancel}
        title="적용 중인 Run 을 취소합니다"
        destructive
        busy={cancelling}
        confirmLabel="적용 중 취소"
        onConfirm={handleCancel}
        description="Apply 가 이미 리소스를 바꾸고 있습니다. 지금 멈추면 일부만 적용된 채로 남을 수 있습니다. 취소한 뒤 다시 Plan 을 실행해 지금 인프라와 코드의 차이를 확인하세요."
      />

      {run.status === 'needs_confirmation' && (
        <ApprovalPanel run={run} workspace={workspace} onApproved={() => { refetch(); onRunUpdated?.() }} />
      )}

      <div className="flex flex-wrap items-start gap-5">
        <div className="flex min-w-0 flex-[2_1_560px] flex-col gap-5">
          {run.status === 'failed' && (
            <FailureCard run={run} onReplan={handleReplan} canReplan={hasPermission('run:create')} />
          )}
          <AiSummaryCard run={run} />
          {planDone && <DriftSection run={run} />}
          {planDone && <ChangesSection run={run} />}
          <LogPanel run={run} applyRun={applyRun} apply={apply} />
        </div>
        <div className="flex min-w-0 flex-[1_1_300px] flex-col gap-5">
          {run.policy_status && run.policy_status !== 'none' && <PolicyResultPanel run={run} />}
          <EnvCard run={run} workspace={workspace} />
        </div>
      </div>
    </div>
  )
}
