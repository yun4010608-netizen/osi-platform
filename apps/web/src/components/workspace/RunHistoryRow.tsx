import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Badge } from '@/components/ui/badge'
import { runStatusLabel } from '@/lib/run-display'
import { RunStatusBadge } from '@/components/run/RunStatusBadge'
import { formatRelativeTime } from '@/lib/format'
import type { Run, RunOperation } from '@/types'

interface RunHistoryRowProps {
  run: Run
}

const OPERATION_LABEL: Record<RunOperation, string> = {
  plan: 'Plan',
  apply: 'Apply',
  destroy: 'Destroy',
}

function formatDuration(seconds?: number | null): string {
  if (seconds == null) return '-'
  if (seconds < 60) return `${seconds}초`
  const min = Math.floor(seconds / 60)
  const sec = seconds % 60
  return `${min}분 ${sec}초`
}

/** commit SHA를 7자로 축약 */
function shortSha(sha: string): string {
  return sha.slice(0, 7)
}

/** plan_summary 인라인 표시 (+N ~N -N) */
function PlanSummaryInline({ additions, changes, destructions }: { additions: number; changes: number; destructions: number }) {
  return (
    <span className="inline-flex items-center gap-2 text-xs font-mono">
      <span className="text-green-600 dark:text-green-400">+{additions}</span>
      <span className="text-yellow-600 dark:text-yellow-400">~{changes}</span>
      <span className="text-red-600 dark:text-red-400">-{destructions}</span>
    </span>
  )
}

/** Run 히스토리 행 (클릭 시 상세 확장) */
export function RunHistoryRow({ run }: RunHistoryRowProps) {
  const [expanded, setExpanded] = useState(false)

  return (
    <div>
      <div
        role="button"
        tabIndex={0}
        data-testid={`run-row-${run.id}`}
        className="grid grid-cols-5 items-center gap-4 rounded-md px-4 py-3 text-sm transition-colors hover:bg-muted/50 cursor-pointer"
        onClick={() => setExpanded(prev => !prev)}
        onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); setExpanded(prev => !prev) } }}
      >
        <div>
          <Badge variant={run.operation === 'destroy' ? 'destructive' : 'outline'}>{OPERATION_LABEL[run.operation]}</Badge>
          {run.triggered_by === 'vcs' && (
            <Badge variant="secondary" className="ml-1 bg-blue-100 text-blue-800 dark:bg-blue-900 dark:text-blue-200" data-testid="vcs-badge">VCS</Badge>
          )}
          {run.is_speculative && (
            <Badge variant="secondary" className="ml-1 bg-purple-100 text-purple-800 dark:bg-purple-900 dark:text-purple-200" data-testid="speculative-badge">Speculative</Badge>
          )}
        </div>
        <div>
          <RunStatusBadge status={run.status} label={runStatusLabel(run)} />
        </div>
        <div className="text-muted-foreground">
          {run.vcs_metadata?.commit_message
            ? <span data-testid="commit-message" title={run.vcs_metadata.commit_message}>{run.vcs_metadata.commit_message}</span>
            : run.triggered_by}
        </div>
        <div className="text-muted-foreground">{formatRelativeTime(run.created_at)}</div>
        <div className="flex items-center gap-3">
          <span className="text-muted-foreground">{formatDuration(run.duration_seconds)}</span>
          {run.plan_summary && (
            <PlanSummaryInline
              additions={run.plan_summary.additions}
              changes={run.plan_summary.changes}
              destructions={run.plan_summary.destructions}
            />
          )}
        </div>
      </div>

      {expanded && (
        <div data-testid={`run-detail-${run.id}`} className="border-t bg-muted/30 px-4 py-3 text-sm space-y-2">
          <div className="flex items-center gap-4">
            <span className="text-muted-foreground">ID:</span>
            <Link to={`/runs/${run.id}`} className="text-primary hover:underline">{run.id}</Link>
          </div>
          {run.vcs_metadata?.commit_sha && (
            <div className="flex items-center gap-4">
              <span className="text-muted-foreground">커밋:</span>
              <code className="text-xs" data-testid="commit-sha">{shortSha(run.vcs_metadata.commit_sha)}</code>
            </div>
          )}
          {run.vcs_metadata?.pr_number != null && (
            <div className="flex items-center gap-4">
              <span className="text-muted-foreground">PR:</span>
              <span data-testid="pr-number">#{run.vcs_metadata.pr_number}</span>
            </div>
          )}
          {run.plan_summary && (
            <div className="flex items-center gap-4">
              <span className="text-muted-foreground">Plan 요약:</span>
              <PlanSummaryInline
                additions={run.plan_summary.additions}
                changes={run.plan_summary.changes}
                destructions={run.plan_summary.destructions}
              />
            </div>
          )}
          {run.started_at && (
            <div className="flex items-center gap-4">
              <span className="text-muted-foreground">시작:</span>
              <span>{formatRelativeTime(run.started_at)}</span>
            </div>
          )}
          {run.completed_at && (
            <div className="flex items-center gap-4">
              <span className="text-muted-foreground">완료:</span>
              <span>{formatRelativeTime(run.completed_at)}</span>
            </div>
          )}
          <div className="pt-1">
            <Link to={`/runs/${run.id}`} className="text-xs text-primary hover:underline">
              상세 페이지로 이동 →
            </Link>
          </div>
        </div>
      )}
    </div>
  )
}
