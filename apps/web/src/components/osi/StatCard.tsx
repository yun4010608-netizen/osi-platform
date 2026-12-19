import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { cn } from '@/lib/utils'

interface StatCardProps {
  label: string
  value: ReactNode
  hint?: ReactNode
  /** 값 색 (승인 대기처럼 주의가 필요한 수) */
  tone?: 'default' | 'warning' | 'danger'
  /** 보조 문구 색 (예: 실패 수만 빨갛게) */
  hintTone?: 'default' | 'danger'
  /** 누르면 그 수의 목록으로 간다 */
  to?: string
  className?: string
}

/** 주요 지표 카드 (개요 화면) */
export function StatCard({ label, value, hint, tone = 'default', hintTone = 'default', to, className }: StatCardProps) {
  const body = (
    <>
      <span className="text-[13px] text-muted-foreground">{label}</span>
      <span
        className={cn(
          'tabular text-[30px] font-semibold leading-tight tracking-[-0.02em]',
          tone === 'warning' && 'text-warning',
          tone === 'danger' && 'text-danger',
        )}
      >
        {value}
      </span>
      {hint && (
        <span className={cn('flex items-center gap-1.5 text-xs', hintTone === 'danger' ? 'text-danger' : 'text-muted-foreground')}>
          {hintTone === 'danger' && <span aria-hidden="true" className="h-1.5 w-1.5 rounded-full bg-danger" />}
          {hint}
        </span>
      )}
    </>
  )
  const box = cn('flex flex-col gap-1.5 rounded-inner border bg-card px-[18px] py-4', className)
  return to ? (
    <Link to={to} className={cn(box, 'transition-colors hover:border-input hover:bg-muted/50')}>
      {body}
    </Link>
  ) : (
    <div className={box}>{body}</div>
  )
}
