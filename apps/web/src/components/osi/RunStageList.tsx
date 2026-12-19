import { cn } from '@/lib/utils'
import { LIVE_STATUSES, RAIL_STAGES, RUN_STATUS_META, currentRailClass } from '@/lib/run-status'
import { runStages, stageNotes, type StageRun } from '@/lib/run-display'

const TEXT_TONE = {
  neutral: 'text-neutral',
  info: 'text-info',
  warning: 'text-warning',
  success: 'text-success',
  policy: 'text-policy',
  danger: 'text-danger',
  muted: 'text-neutral',
} as const

interface RunStageListProps {
  run: StageRun
  className?: string
}

/** 5단계 레일을 이름과 설명까지 펼친 모양 (개요 · Run 상세) */
export function RunStageList({ run, className }: RunStageListProps) {
  const tone = RUN_STATUS_META[run.status]?.tone ?? 'neutral'
  const states = runStages(run)
  const live = LIVE_STATUSES.includes(run.status)
  const notes = stageNotes(run, states)
  return (
    <ol aria-label="Run 단계" className={cn('grid grid-cols-5 gap-1.5', className)}>
      {RAIL_STAGES.map((stage, i) => {
        const state = states[i]
        return (
          <li key={stage} className="flex min-w-0 flex-col gap-1.5" aria-current={state === 'current' ? 'step' : undefined}>
            <span
              aria-hidden="true"
              className={cn(
                'h-1.5 rounded-[3px]',
                state === 'done' && 'bg-ink-2 dark:bg-rail-text',
                state === 'current' && currentRailClass(run.status),
                state === 'pending' && 'bg-pending dark:bg-rail-line',
              )}
            />
            <span
              className={cn(
                'text-xs',
                state === 'current' ? cn('font-semibold', live ? 'text-foreground' : TEXT_TONE[tone]) : 'font-medium',
                state === 'pending' && 'text-muted-foreground',
              )}
            >
              {stage}
            </span>
            <span className="truncate text-xs text-muted-foreground">{notes[i]}</span>
          </li>
        )
      })}
    </ol>
  )
}
