import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

interface FilterChipProps {
  pressed: boolean
  onClick: () => void
  /** 상태 점 색 (Tailwind 배경 클래스) */
  dotClassName?: string
  icon?: ReactNode
  count?: number
  children: ReactNode
}

/** 목록 상태 필터 칩. 눌린 칩은 Ink 로 채운다. */
export function FilterChip({ pressed, onClick, dotClassName, icon, count, children }: FilterChipProps) {
  return (
    <button
      type="button"
      aria-pressed={pressed}
      onClick={onClick}
      className={cn(
        'inline-flex h-[34px] items-center gap-2 rounded-full border px-3 text-[13px] font-medium transition-colors',
        pressed
          ? 'border-foreground bg-foreground text-background'
          : 'border-input bg-card text-foreground hover:bg-muted',
      )}
    >
      {dotClassName && <span aria-hidden="true" className={cn('h-1.5 w-1.5 rounded-full', dotClassName)} />}
      {icon}
      {children}
      {count != null && (
        <span className={cn('font-mono text-xs', pressed ? 'text-background/75' : 'text-muted-foreground')}>{count}</span>
      )}
    </button>
  )
}
