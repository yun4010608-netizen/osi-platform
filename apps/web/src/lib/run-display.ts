import type { PlanSummary, PolicyCheckResult, Run, RunApproval } from '@/types'
import { RUN_STATUS_META, railStages, type RailState } from '@/lib/run-status'

/** Run 작업 이름 (CLI 와 같은 말을 쓴다) */
export function operationLabel(run: Pick<Run, 'operation' | 'is_speculative'>): string {
  if (run.is_speculative) return 'Speculative Plan'
  switch (run.operation) {
    case 'plan':
      return 'Plan'
    case 'apply':
      return 'Apply'
    case 'destroy':
      return 'Destroy'
    default:
      return run.operation
  }
}

const TRIGGER_LABELS: Record<string, string> = {
  ui: 'UI',
  api: 'API',
  cli: 'CLI',
  vcs: 'VCS',
  webhook: 'VCS',
  schedule: '예약',
  auto_apply: '자동 적용',
}

/** 누가·무엇이 Run 을 시작했는지 (예: "VCS · jlee", "PR #218") */
export function triggerLabel(run: Pick<Run, 'triggered_by' | 'vcs_metadata' | 'is_speculative'>): string {
  const meta = run.vcs_metadata
  if (meta?.pr_number) return `PR #${meta.pr_number}`
  const base = TRIGGER_LABELS[run.triggered_by] ?? run.triggered_by
  return meta?.sender_username ? `${base} · ${meta.sender_username}` : base
}

const DAY_MS = 86_400_000

/** 서버 시각 (UTC 인데 시간대 표시가 없을 수 있다) → epoch ms */
export function serverTime(dateStr: string): number {
  const normalized = dateStr.endsWith('Z') || /[+-]\d{2}:\d{2}$/.test(dateStr) ? dateStr : `${dateStr}Z`
  return Date.parse(normalized)
}

/** 확인이 필요한 Run: 승인 대기 · 정책 차단 · 최근 24시간 실패. 오래된 순. */
export function attentionRuns(runs: Run[], now = Date.now()): Run[] {
  return runs
    .filter(
      (r) =>
        r.status === 'needs_confirmation' ||
        r.status === 'policy_blocked' ||
        (r.status === 'failed' && now - serverTime(r.created_at) < DAY_MS),
    )
    .sort((a, b) => serverTime(a.created_at) - serverTime(b.created_at))
}

/** 초 → "4s", "2m 12s", "1h 5m" (CLI 와 같은 짧은 표기) */
export function formatSeconds(seconds: number | null | undefined): string {
  if (seconds == null || !Number.isFinite(seconds) || seconds < 0) return '—'
  const s = Math.round(seconds)
  if (s < 60) return `${s}s`
  if (s < 3600) return `${Math.floor(s / 60)}m ${s % 60}s`
  return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`
}

const POLICY_NOTES: Record<string, string> = {
  passed: '통과',
  warned: '경고',
  blocked: '차단',
  error: '검사 오류',
  none: '검사 없음',
}

/**
 * Apply 단계에 들어섰는가. 승인 뒤 Apply 는 같은 Run 에서 돌고, 백엔드는 그동안에도 status 를
 * running 으로 둔다. plan_output 이 이미 있거나 apply_output 이 생겼으면 Apply 단계다.
 */
export function inApplyPhase(run: Pick<Run, 'status' | 'plan_output' | 'apply_output'>): boolean {
  if (run.apply_output || run.status === 'applying') return true
  return run.status === 'running' && !!run.plan_output
}

export type StageRun = Pick<
  Run,
  | 'status' | 'operation' | 'created_at' | 'started_at' | 'completed_at' | 'policy_status' | 'plan_output' | 'apply_output'
  | 'plan_finished_at' | 'apply_started_at'
>

/**
 * 5단계 레일 아래 적는 짧은 설명 (대기 · Plan · 정책 · 승인 · Apply).
 * 서버가 단계별 시각을 따로 주지 않아, 알 수 있는 것만 적는다.
 */
export function stageNotes(run: StageRun, states: RailState[], now = Date.now()): string[] {
  const started = run.started_at ? serverTime(run.started_at) : null
  const ended = run.completed_at ? serverTime(run.completed_at) : null
  // started_at~completed_at 이 Plan 시간과 같은 경우는 Apply 를 하지 않은 Run 뿐이다
  const planOnly = run.operation !== 'apply' && !inApplyPhase(run)
  const runFor = started != null ? formatSeconds(((ended ?? now) - started) / 1000) : null
  const planEnded = run.plan_finished_at ? serverTime(run.plan_finished_at) : null
  const applyStarted = run.apply_started_at ? serverTime(run.apply_started_at) : null
  const failed = run.status === 'failed'
  const cancelled = run.status === 'cancelled'
  const terminal = failed || cancelled || run.status === 'completed'

  return states.map((state, i) => {
    // 끝난 Run 의 뒤 단계: 변경 없이 끝난 Plan 은 필요 없었고, 실패·취소는 가지 못했다
    if (state === 'pending') return terminal ? (run.status === 'completed' ? '필요 없음' : '실행 안 됨') : i === 4 ? '대기' : '—'
    if (state === 'current' && cancelled && i !== 3) return '취소됨'
    switch (i) {
      case 0:
        if (state === 'current') return '대기 중'
        return started != null ? formatSeconds((started - serverTime(run.created_at)) / 1000) : '완료'
      case 1:
        if (state === 'current' && failed) return '실패'
        if (!planOnly) return started != null && planEnded != null ? formatSeconds((planEnded - started) / 1000) : '완료'
        return runFor ?? (state === 'current' ? '진행 중' : '완료')
      case 2:
        return POLICY_NOTES[run.policy_status ?? 'none'] ?? '—'
      case 3:
        if (state === 'current') return run.status === 'cancelled' ? '폐기됨' : '승인 필요'
        return '승인됨'
      default:
        if (state === 'current') return failed ? '실패' : '적용 중'
        return applyStarted != null && ended != null ? formatSeconds((ended - applyStarted) / 1000) : '완료'
    }
  })
}

/** 경과 시간 (분 단위, 한국어): "1분 미만", "12분", "1시간 5분" */
export function formatElapsed(ms: number): string {
  if (!Number.isFinite(ms) || ms < 60_000) return '1분 미만'
  const min = Math.floor(ms / 60_000)
  if (min < 60) return `${min}분`
  return `${Math.floor(min / 60)}시간 ${min % 60}분`
}

/** Run 이 거치는 흐름 (머리의 상태 배지 옆) */
export function flowLabel(run: Pick<Run, 'operation' | 'is_speculative'>): string {
  if (run.is_speculative) return 'Speculative Plan · Apply 없음'
  if (run.operation === 'destroy') return 'Destroy Plan → Destroy'
  if (run.operation === 'apply') return 'Apply'
  return 'Plan → Apply'
}

/** run.policy_result (JSON 문자열) → 결과. 깨진 값이면 null. */
export function parsePolicyResult(raw?: string | null): PolicyCheckResult | null {
  if (!raw) return null
  try {
    return JSON.parse(raw) as PolicyCheckResult
  } catch {
    return null
  }
}

type StopRun = Pick<Run, 'status' | 'started_at' | 'plan_finished_at' | 'apply_started_at' | 'plan_output' | 'apply_output'>

/**
 * 취소된 Run 이 멈춘 단계 (0 대기 · 1 Plan · 3 승인 · 4 Apply). 백엔드는 큐에서 취소, Plan 중 취소, Plan 폐기를
 * 모두 cancelled 로 두므로 단계별 시각으로 가른다. 승인 단계에서 멈췄으면 Plan 을 폐기한 것이다.
 */
export function cancelledAt(run: StopRun): number {
  if (run.apply_started_at || inApplyPhase(run)) return 4
  if (run.plan_finished_at || run.plan_output) return 3
  if (run.started_at) return 1
  return 0
}

/** 상태 이름. 취소된 Run 은 '폐기됨'(승인 단계에서 Plan 을 버림)과 '취소됨'을 나눈다. */
export function runStatusLabel(run: StopRun): string {
  if (run.status === 'cancelled') return cancelledAt(run) === 3 ? '폐기됨' : '취소됨'
  return RUN_STATUS_META[run.status]?.label ?? run.status
}

/** 5단계 레일 모양 (취소된 Run 은 멈춘 단계에서 끝난다) */
export function runStages(run: StopRun & Pick<Run, 'operation'>): RailState[] {
  return railStages(run.status, run.operation, inApplyPhase(run), run.status === 'cancelled' ? cancelledAt(run) : undefined)
}

/** 바뀌는 리소스 수: "추가 2 · 삭제 3", "변경 없음". Plan 요약이 없으면 null. */
export function changeCounts(summary?: PlanSummary | null): string | null {
  if (!summary) return null
  const parts = [
    summary.additions ? `추가 ${summary.additions}` : null,
    summary.changes ? `변경 ${summary.changes}` : null,
    summary.destructions ? `삭제 ${summary.destructions}` : null,
  ].filter(Boolean)
  if (parts.length) return parts.join(' · ')
  return summary.has_output_changes ? 'Output 만 변경' : '변경 없음'
}

type TitleRun = StopRun & Pick<Run, 'vcs_metadata' | 'operation' | 'is_speculative' | 'plan_summary'>

/** 커밋 메시지 첫 줄 (Run 제목으로 쓴다) */
function commitTitle(run: Pick<Run, 'vcs_metadata'>): string | undefined {
  return run.vcs_metadata?.commit_message?.split('\n')[0]?.trim() || undefined
}

/** 제목이 커밋 메시지인가. 아니면 제목에 이미 작업 이름이 들어 있어 옆에 또 적지 않는다. */
export function hasCommitTitle(run: Pick<Run, 'vcs_metadata'>): boolean {
  return commitTitle(run) != null
}

/**
 * 무엇을 해서 어떻게 됐는지: "Apply · 삭제 3", "Plan · 변경 없음", "Plan 실패", "Plan 폐기".
 * 승인 뒤 같은 Run 으로 Apply 했으면 Apply(Destroy) 로 부른다.
 */
export function runOutcome(run: TitleRun): string {
  const applied = run.operation !== 'apply' && inApplyPhase(run)
  const verb = applied ? (run.operation === 'destroy' ? 'Destroy' : 'Apply') : operationLabel(run)
  const counts = changeCounts(run.plan_summary)
  switch (run.status) {
    case 'failed':
      return `${verb} 실패`
    case 'cancelled':
      return cancelledAt(run) === 3 ? `${operationLabel(run)} 폐기` : `${verb} 취소`
    case 'queued':
    case 'pending':
      return `${verb} 대기`
    case 'running':
    case 'applying':
      return `${verb} 실행 중`
    case 'policy_blocked':
      return `${verb} · 정책 차단`
    default:
      return counts ? `${verb} · ${counts}` : verb
  }
}

/** Run 제목: 커밋 메시지가 있으면 첫 줄, 없으면 결과 (runOutcome) */
export function runTitle(run: TitleRun): string {
  return commitTitle(run) ?? runOutcome(run)
}

/** 승인 단계에서 누가 결정했는가 (승인 또는 폐기). 서버가 기록한 마지막 결정. */
export interface StageDecision {
  kind: 'approved' | 'rejected'
  who: string
  at?: string | null
}

export function latestDecision(approvals: RunApproval[]): StageDecision | null {
  const decided = approvals
    .filter((a) => a.status === 'approved' || a.status === 'rejected')
    .sort((a, b) => serverTime(b.responded_at ?? b.created_at ?? '') - serverTime(a.responded_at ?? a.created_at ?? ''))
  const last = decided[0]
  return last ? { kind: last.status as StageDecision['kind'], who: last.approver_id, at: last.responded_at } : null
}
