import { cn } from '@/lib/utils'
import { RUN_STATUS_META, TONE_CLASSES } from '@/lib/run-status'
import type { RunStatus } from '@/types'

interface RunStatusBadgeProps {
  status: RunStatus
  /** 상태 이름을 바꿔 쓸 때 (취소된 Run 의 '취소됨' / '폐기됨', runStatusLabel) */
  label?: string
  className?: string
}

/** Run 상태 배지 (디자인 시스템 "Run 상태 언어": 점 + 이름) */
export function RunStatusBadge({ status, label, className }: RunStatusBadgeProps) {
  const meta = RUN_STATUS_META[status] ?? { label: status, tone: 'neutral' as const }
  const tone = TONE_CLASSES[meta.tone]
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 py-0.5 text-xs font-semibold',
        tone.pill,
        className,
      )}
    >
      <span aria-hidden="true" className={cn('h-1.5 w-1.5 rounded-full', tone.dot)} />
      {label ?? meta.label}
    </span>
  )
}
