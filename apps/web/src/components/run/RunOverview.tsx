import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { formatRelativeTime } from '@/lib/format'
import { runStatusLabel } from '@/lib/run-display'
import { RunStatusBadge } from './RunStatusBadge'
import type { Run } from '@/types'

interface RunOverviewProps {
  run: Run
}

function formatDuration(seconds: number | null | undefined): string {
  if (seconds == null) return '-'
  if (seconds < 60) return `${seconds}초`
  const min = Math.floor(seconds / 60)
  const sec = seconds % 60
  return sec > 0 ? `${min}분 ${sec}초` : `${min}분`
}

/** Run 개요 탭 */
export function RunOverview({ run }: RunOverviewProps) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">Run 정보</CardTitle>
      </CardHeader>
      <CardContent>
        <dl className="grid gap-4 sm:grid-cols-2">
          <div>
            <dt className="text-sm font-medium text-muted-foreground">오퍼레이션</dt>
            <dd className="mt-1 text-sm">{run.operation === 'plan' ? 'Plan' : 'Apply'}</dd>
          </div>
          <div>
            <dt className="text-sm font-medium text-muted-foreground">상태</dt>
            <dd className="mt-1"><RunStatusBadge status={run.status} label={runStatusLabel(run)} /></dd>
          </div>
          <div>
            <dt className="text-sm font-medium text-muted-foreground">실행자</dt>
            <dd className="mt-1 text-sm">{run.vcs_metadata?.sender_username || run.triggered_by}</dd>
          </div>
          <div>
            <dt className="text-sm font-medium text-muted-foreground">생성일</dt>
            <dd className="mt-1 text-sm">{formatRelativeTime(run.created_at)}</dd>
          </div>
          <div>
            <dt className="text-sm font-medium text-muted-foreground">시작일</dt>
            <dd className="mt-1 text-sm">{run.started_at ? formatRelativeTime(run.started_at) : '-'}</dd>
          </div>
          <div>
            <dt className="text-sm font-medium text-muted-foreground">완료일</dt>
            <dd className="mt-1 text-sm">{run.completed_at ? formatRelativeTime(run.completed_at) : '-'}</dd>
          </div>
          <div>
            <dt className="text-sm font-medium text-muted-foreground">소요 시간</dt>
            <dd className="mt-1 text-sm">{formatDuration(run.duration_seconds)}</dd>
          </div>
          <div>
            <dt className="text-sm font-medium text-muted-foreground">워크스페이스</dt>
            <dd className="mt-1 text-sm">{run.workspace_name || run.workspace_id}</dd>
          </div>
        </dl>
      </CardContent>
    </Card>
  )
}
