import type { RunOperation, RunStatus } from '@/types'

/**
 * Run 상태 언어 (디자인 시스템). 모든 화면이 같은 이름·색·5단계 레일을 쓴다.
 * 상태 색은 늘 점이나 기호와 함께 쓴다 (색만으로 구분하지 않는다).
 */
export type RunTone = 'neutral' | 'info' | 'warning' | 'success' | 'policy' | 'danger' | 'muted'

export const RUN_STATUS_META: Record<RunStatus, { label: string; tone: RunTone }> = {
  queued: { label: '대기 중', tone: 'neutral' },
  pending: { label: '대기 중', tone: 'neutral' },
  // running 은 Plan 과 승인 뒤 Apply 를 모두 뜻한다 (백엔드가 둘 다 running 으로 둔다)
  running: { label: '실행 중', tone: 'info' },
  needs_confirmation: { label: '승인 대기', tone: 'warning' },
  applying: { label: '적용 중', tone: 'info' },
  completed: { label: '완료', tone: 'success' },
  policy_blocked: { label: '정책 차단', tone: 'policy' },
  failed: { label: '실패', tone: 'danger' },
  // 어디서 멈췄는지 아는 화면은 runStatusLabel 로 '취소됨' / '폐기됨' 을 나눠 쓴다
  cancelled: { label: '취소 · 폐기', tone: 'muted' },
}

export const TONE_CLASSES: Record<RunTone, { pill: string; dot: string; rail: string }> = {
  neutral: { pill: 'bg-neutral-bg text-neutral', dot: 'bg-neutral', rail: 'bg-neutral' },
  info: { pill: 'bg-info-bg text-info', dot: 'bg-info', rail: 'bg-info' },
  warning: { pill: 'bg-warning-bg text-warning', dot: 'bg-warning-dot', rail: 'bg-warning-dot' },
  success: { pill: 'bg-success-bg text-success', dot: 'bg-success', rail: 'bg-success' },
  policy: { pill: 'bg-policy-bg text-policy', dot: 'bg-policy', rail: 'bg-policy' },
  danger: { pill: 'bg-danger-bg text-danger', dot: 'bg-danger', rail: 'bg-danger' },
  muted: { pill: 'bg-neutral-bg text-neutral', dot: 'bg-neutral-dot', rail: 'bg-neutral-dot' },
}

/** 진행 중이거나 사람을 기다리는 상태. 이때 지금 단계는 라임(지금 볼 곳)으로 칠한다. 끝난 Run 은 상태 색. */
export const LIVE_STATUSES: readonly RunStatus[] = ['queued', 'pending', 'running', 'applying', 'needs_confirmation']

/** 레일의 지금 칸 색: 진행·대기 중이면 라임, 끝났으면 상태 색 */
export function currentRailClass(status: RunStatus): string {
  return LIVE_STATUSES.includes(status)
    ? 'bg-signal ring-1 ring-inset ring-signal-edge dark:ring-0'
    : TONE_CLASSES[RUN_STATUS_META[status]?.tone ?? 'neutral'].rail
}

/** 5단계 레일: 대기 · Plan · 정책 · 승인 · Apply */
export const RAIL_STAGES = ['대기', 'Plan', '정책', '승인', 'Apply'] as const

export type RailState = 'done' | 'current' | 'pending'

/**
 * 상태별 레일 모양. current 는 지금 단계 (상태 색), 앞은 done (Ink), 뒤는 pending (Line).
 * 레일은 장식이라 상태 배지와 늘 같이 둔다.
 *
 * plan · destroy Run 은 승인 뒤 같은 Run 으로 Apply 한다. 백엔드는 이때도 status 를 running · failed ·
 * completed 로 두므로, Apply 단계에 들어섰는지(applyPhase)를 따로 받는다 (inApplyPhase 참고).
 * operation 이 apply 인 Run 은 예전 방식의 Apply 전용 Run 이다.
 */
export function railStages(
  status: RunStatus,
  operation?: RunOperation,
  applyPhase = false,
  /** 취소된 Run 이 멈춘 단계 (cancelledAt). 모르면 승인 단계로 본다 */
  stoppedAt = 3,
): RailState[] {
  const at = (index: number): RailState[] =>
    RAIL_STAGES.map((_, i) => (i < index ? 'done' : i === index ? 'current' : 'pending'))
  const applying = applyPhase || operation === 'apply'
  switch (status) {
    case 'queued':
    case 'pending':
      return at(0)
    case 'running':
    case 'failed':
      return at(applying ? 4 : 1)
    case 'policy_blocked':
      return at(2)
    case 'needs_confirmation':
      return at(3)
    case 'applying':
      return at(4)
    case 'cancelled':
      return at(stoppedAt)
    case 'completed':
      // Apply 없이 끝난 Run (Speculative Plan, 변경 없는 Plan) 은 승인·Apply 를 거치지 않는다
      return applying
        ? RAIL_STAGES.map(() => 'done')
        : RAIL_STAGES.map((_, i) => (i <= 2 ? 'done' : 'pending'))
  }
}
