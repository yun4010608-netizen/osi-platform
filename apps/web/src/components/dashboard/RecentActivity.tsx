import { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { RunStatusBadge } from '@/components/run/RunStatusBadge'
import { ChangeCounts } from '@/components/osi/ChangeCounts'
import { formatRelativeTime } from '@/lib/format'
import { RunRail } from '@/components/osi/RunRail'
import { cancelledAt, inApplyPhase, operationLabel, runStatusLabel, triggerLabel } from '@/lib/run-display'
import type { Run } from '@/types'

interface RecentActivityProps {
  runs: Run[]
  loading: boolean
}

/** 대시보드에 표시할 최근 실행 최대 개수 */
const MAX_RECENT = 40
/** 페이지당 행 수 */
const PAGE_SIZE = 10

/** 최근 Run 표 (Run · 작업 · 상태 · 변경 · 트리거 · 시간). 최근 40개를 페이지로 나눈다. */
export function RecentActivity({ runs, loading }: RecentActivityProps) {
  const [page, setPage] = useState(1)

  const recent = useMemo(() => runs.slice(0, MAX_RECENT), [runs])
  const totalPages = Math.max(1, Math.ceil(recent.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const pageRuns = recent.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  return (
    <section aria-labelledby="recent" className="min-w-0 flex-[2_1_560px] overflow-hidden rounded-card border bg-card">
      <div className="flex items-center justify-between gap-2 px-5 py-4">
        <h2 id="recent" className="text-base font-semibold">
          최근 Run
          {!loading && recent.length > 0 && (
            <span className="ml-2 text-[13px] font-normal text-muted-foreground">{recent.length}건</span>
          )}
        </h2>
        <Link to="/workspaces" className="text-[13px] text-[#1E47C2] hover:text-foreground dark:text-info">
          워크스페이스 보기
        </Link>
      </div>

      {loading ? (
        <div className="space-y-2 px-5 pb-5">
          {Array.from({ length: 5 }).map((_, i) => (
            <Skeleton key={i} className="h-10 w-full" />
          ))}
        </div>
      ) : recent.length === 0 ? (
        <p className="border-t border-line-soft px-5 py-8 text-center text-sm text-muted-foreground dark:border-border">
          최근 활동이 없습니다.
        </p>
      ) : (
        <>
          <div className="relative overflow-x-auto">
            <table className="w-full min-w-[680px] border-collapse text-[13px]">
              <thead>
                <tr className="bg-muted text-left text-xs text-muted-foreground">
                  <th scope="col" className="px-5 py-2.5 font-medium">Run</th>
                  <th scope="col" className="px-3 py-2.5 font-medium">작업</th>
                  <th scope="col" className="px-3 py-2.5 font-medium">상태</th>
                  <th scope="col" className="px-3 py-2.5 font-medium">변경</th>
                  <th scope="col" className="px-3 py-2.5 font-medium">트리거</th>
                  <th scope="col" className="px-5 py-2.5 text-right font-medium">시간</th>
                </tr>
              </thead>
              <tbody>
                {pageRuns.map((run) => (
                  <tr key={run.id} className="border-t border-line-soft hover:bg-muted/60 dark:border-border">
                    <td className="px-5 py-3">
                      <Link to={`/runs/${run.id}`} className="flex flex-col text-foreground">
                        <span className="font-semibold">{run.workspace_name ?? run.workspace_id}</span>
                        <span className="font-mono text-xs text-muted-foreground">{run.id}</span>
                      </Link>
                    </td>
                    <td className="px-3 py-3">{operationLabel(run)}</td>
                    <td className="px-3 py-3">
                      <span className="flex flex-col items-start gap-1.5">
                        <RunStatusBadge status={run.status} label={runStatusLabel(run)} />
                        <RunRail
                          status={run.status}
                          operation={run.operation}
                          applyPhase={inApplyPhase(run)}
                          stoppedAt={run.status === 'cancelled' ? cancelledAt(run) : undefined}
                        />
                      </span>
                    </td>
                    <td className="px-3 py-3">
                      <ChangeCounts
                        add={run.plan_summary?.additions}
                        change={run.plan_summary?.changes}
                        destroy={run.plan_summary?.destructions}
                      />
                    </td>
                    <td className="px-3 py-3 text-ink-2 dark:text-muted-foreground">{triggerLabel(run)}</td>
                    <td className="whitespace-nowrap px-5 py-3 text-right text-muted-foreground">
                      {formatRelativeTime(run.created_at)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          {totalPages > 1 && (
            <div className="flex items-center justify-between border-t border-line-soft px-5 py-3 dark:border-border">
              <span className="text-xs text-muted-foreground">
                {recent.length}건 중 {(currentPage - 1) * PAGE_SIZE + 1}-{Math.min(currentPage * PAGE_SIZE, recent.length)}
              </span>
              <div className="flex items-center gap-1">
                <Button
                  variant="outline"
                  size="icon"
                  className="h-8 w-8"
                  disabled={currentPage <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                  aria-label="이전 페이지"
                >
                  <ChevronLeft className="h-4 w-4" />
                </Button>
                <span className="px-3 text-sm">
                  {currentPage} / {totalPages}
                </span>
                <Button
                  variant="outline"
                  size="icon"
                  className="h-8 w-8"
                  disabled={currentPage >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                  aria-label="다음 페이지"
                >
                  <ChevronRight className="h-4 w-4" />
                </Button>
              </div>
            </div>
          )}
        </>
      )}
    </section>
  )
}
