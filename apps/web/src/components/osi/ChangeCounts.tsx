import { cn } from '@/lib/utils'

interface ChangeCountsProps {
  add?: number | null
  change?: number | null
  destroy?: number | null
  className?: string
}

/**
 * 리소스 변경 수 (CLI 와 같은 기호: + 추가, ~ 변경, − 삭제). 0 은 흐리게.
 * 수를 모르면 "—", 모두 0 이면 "변경 없음".
 */
export function ChangeCounts({ add, change, destroy, className }: ChangeCountsProps) {
  if (add == null && change == null && destroy == null) {
    return <span className={cn('font-mono text-[12.5px] text-muted-foreground', className)}>—</span>
  }
  const a = add ?? 0
  const c = change ?? 0
  const d = destroy ?? 0
  if (a === 0 && c === 0 && d === 0) {
    return <span className={cn('text-[13px] text-muted-foreground', className)}>변경 없음</span>
  }
  return (
    <span
      className={cn('inline-flex gap-2 whitespace-nowrap font-mono text-[12.5px]', className)}
      aria-label={`추가 ${a}, 변경 ${c}, 삭제 ${d}`}
    >
      <span className={a > 0 ? 'text-success' : 'text-muted-foreground'}>+{a}</span>
      <span className={c > 0 ? 'text-warning' : 'text-muted-foreground'}>~{c}</span>
      <span className={d > 0 ? 'text-danger' : 'text-muted-foreground'}>−{d}</span>
    </span>
  )
}

interface ChangeChipProps {
  kind: 'add' | 'change' | 'destroy' | 'replace'
  count: number
}

const CHIP = {
  add: { sign: '+', label: '추가', className: 'bg-success-bg text-success' },
  change: { sign: '~', label: '변경', className: 'bg-warning-bg text-warning' },
  destroy: { sign: '−', label: '삭제', className: 'bg-danger-bg text-danger' },
  // 교체는 삭제 색을 쓴다: 리소스가 사라졌다 다시 생기는 순간이 있다
  replace: { sign: '±', label: '교체', className: 'bg-danger-bg text-danger' },
} as const

/** 변경 칩 (예: "+2 추가") */
export function ChangeChip({ kind, count }: ChangeChipProps) {
  const chip = CHIP[kind]
  return (
    <span className={cn('inline-flex h-7 items-center gap-1.5 rounded-badge px-2 text-[12.5px] font-medium', chip.className)}>
      <span className="font-mono font-bold">
        {chip.sign}
        {count}
      </span>
      {chip.label}
    </span>
  )
}
