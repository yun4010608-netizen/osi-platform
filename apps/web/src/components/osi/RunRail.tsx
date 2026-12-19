import { cn } from '@/lib/utils'
import { RAIL_STAGES, currentRailClass, railStages } from '@/lib/run-status'
import type { RunOperation, RunStatus } from '@/types'

interface RunRailProps {
  status: RunStatus
  operation?: RunOperation
  /** Apply 단계에 들어섰는가 (inApplyPhase) */
  applyPhase?: boolean
  /** 취소된 Run 이 멈춘 단계 (cancelledAt) */
  stoppedAt?: number
  className?: string
}

/**
 * 5단계 레일 (대기 · Plan · 정책 · 승인 · Apply). 목록·개요·상세 어디서든 같은 모양.
 * 장식이라 스크린 리더에는 숨기고, 상태 배지와 늘 같이 둔다.
 */
export function RunRail({ status, operation, applyPhase, stoppedAt, className }: RunRailProps) {
  const states = railStages(status, operation, applyPhase, stoppedAt)
  const at = states.indexOf('current')
  return (
    <>
      <span aria-hidden="true" data-testid="run-rail" className={cn('flex gap-[3px]', className)}>
        {states.map((state, i) => (
          <span
            key={i}
            data-state={state}
            className={cn(
              'h-1 w-3.5 rounded-sm',
              state === 'done' && 'bg-ink-2 dark:bg-rail-text',
              state === 'current' && currentRailClass(status),
              state === 'pending' && 'bg-pending dark:bg-rail-line',
            )}
          />
        ))}
      </span>
      {/* 레일은 장식이지만 "어디서 멈췄는지"는 화면 읽기 프로그램에도 알린다 */}
      {at >= 0 && <span className="sr-only">{RAIL_STAGES[at]} 단계</span>}
    </>
  )
}
