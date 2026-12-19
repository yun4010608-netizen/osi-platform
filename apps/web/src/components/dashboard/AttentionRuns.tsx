import { Link } from 'react-router-dom'
import { buttonVariants } from '@/components/ui/button'
import { RunStatusBadge } from '@/components/run/RunStatusBadge'
import { RunRail } from '@/components/osi/RunRail'
import { ChangeCounts } from '@/components/osi/ChangeCounts'
import { formatRelativeTime } from '@/lib/format'
import { attentionRuns, inApplyPhase, runTitle, runStatusLabel } from '@/lib/run-display'
import { cn } from '@/lib/utils'
import type { Run } from '@/types'

const ACTION: Partial<Record<Run['status'], { label: string; primary: boolean }>> = {
  needs_confirmation: { label: '검토', primary: true },
  policy_blocked: { label: '결과 보기', primary: false },
  failed: { label: '로그 보기', primary: false },
}

interface AttentionRunsProps {
  runs: Run[]
  /** 아직 받지 못했거나 받지 못했으면 "없다"고 말하지 않는다 */
  loading?: boolean
  failed?: boolean
}

/** 개요: 사람이 봐야 하는 Run 목록 */
export function AttentionRuns({ runs, loading = false, failed = false }: AttentionRunsProps) {
  const items = attentionRuns(runs)
  const known = !loading && !failed
  return (
    <section aria-labelledby="attn" className="overflow-hidden rounded-card border bg-card">
      <div className="flex flex-wrap items-center justify-between gap-2 px-5 py-4">
        <div className="flex items-center gap-2.5">
          <h2 id="attn" className="text-base font-semibold">확인이 필요한 Run</h2>
          <span className="rounded-full bg-foreground px-2 font-mono text-xs text-background">{known ? items.length : '—'}</span>
        </div>
        <span className="text-xs text-muted-foreground">승인 대기 · 정책 차단 · 24시간 안의 실패 Run 을 오래된 순으로 보여 줍니다</span>
      </div>
      {!known || items.length === 0 ? (
        <p className="border-t border-line-soft px-5 py-6 text-[13px] text-muted-foreground dark:border-border">
          {loading ? 'Run 을 불러오는 중…' : failed ? 'Run 을 불러오지 못해 확인할 Run 이 있는지 모릅니다.' : '지금 확인할 Run 이 없습니다.'}
        </p>
      ) : (
        items.map((run) => {
          const action = ACTION[run.status]
          return (
            <div
              key={run.id}
              className="flex flex-wrap items-center gap-x-5 gap-y-2.5 border-t border-line-soft px-5 py-3.5 hover:bg-muted/60 dark:border-border"
            >
              <span className="w-[108px] flex-none">
                <RunStatusBadge status={run.status} label={runStatusLabel(run)} />
              </span>
              <div className="flex min-w-0 flex-[1_1_300px] flex-col gap-0.5">
                <span className="flex flex-wrap items-baseline gap-x-2.5 gap-y-1">
                  <span className="font-semibold">{run.workspace_name ?? run.workspace_id}</span>
                  <span className="font-mono text-xs text-muted-foreground">{run.id}</span>
                </span>
                <span className="truncate text-[13px] text-ink-2 dark:text-muted-foreground">{runTitle(run)}</span>
              </div>
              <ChangeCounts
                add={run.plan_summary?.additions}
                change={run.plan_summary?.changes}
                destroy={run.plan_summary?.destructions}
              />
              <RunRail status={run.status} operation={run.operation} applyPhase={inApplyPhase(run)} />
              <span className="w-16 flex-none text-right text-xs text-muted-foreground">
                {formatRelativeTime(run.created_at)}
              </span>
              {action && (
                <Link
                  to={`/runs/${run.id}`}
                  className={cn(buttonVariants({ variant: action.primary ? 'default' : 'outline', size: 'sm' }))}
                >
                  {action.label}
                </Link>
              )}
            </div>
          )
        })
      )}
    </section>
  )
}
