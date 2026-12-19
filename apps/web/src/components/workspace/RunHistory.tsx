import { useState, useMemo } from 'react'
import { Search } from 'lucide-react'
import { Skeleton } from '@/components/ui/skeleton'
import { Button } from '@/components/ui/button'
import { RunStatusBadge } from '@/components/run/RunStatusBadge'
import { ChangeCounts } from '@/components/osi/ChangeCounts'
import { FilterChip } from '@/components/osi/FilterChip'
import { RunStageList } from '@/components/osi/RunStageList'
import { formatRelativeTime } from '@/lib/format'
import { RUN_STATUS_META, TONE_CLASSES } from '@/lib/run-status'
import { RunRail } from '@/components/osi/RunRail'
import { cancelledAt, hasCommitTitle, inApplyPhase, operationLabel, runStatusLabel, runTitle, triggerLabel } from '@/lib/run-display'
import { cn } from '@/lib/utils'
import type { Run, RunStatus } from '@/types'

interface RunHistoryProps {
  runs: Run[]
  loading: boolean
  total: number
  page: number
  totalPages: number
  onPageChange: (page: number) => void
  workspaceId?: string
  selectedRunId?: string | null
  onSelectRun?: (runId: string) => void
}

/** 상태 필터 (대기 중은 queued · pending 을 함께 센다) */
const FILTERS: { key: string; statuses: RunStatus[] }[] = [
  { key: 'running', statuses: ['running'] },
  { key: 'applying', statuses: ['applying'] },
  { key: 'needs_confirmation', statuses: ['needs_confirmation'] },
  { key: 'waiting', statuses: ['queued', 'pending'] },
  { key: 'policy_blocked', statuses: ['policy_blocked'] },
  { key: 'completed', statuses: ['completed'] },
  { key: 'failed', statuses: ['failed'] },
  { key: 'cancelled', statuses: ['cancelled'] },
]

const ACTIVE: RunStatus[] = ['running', 'pending', 'queued', 'needs_confirmation', 'applying', 'policy_blocked']

const PAGE_SIZE = 20

/** 워크스페이스 Runs 탭: 진행 중인 Run · Run 기록(상태 필터 · 검색 · 페이지) */
export function RunHistory({ runs, loading, total, page, totalPages, onPageChange, selectedRunId, onSelectRun }: RunHistoryProps) {
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState<string>('all')

  // apply 전용 Run(plan_run_id 가 있는 예전 2-Run 모델)은 plan Run 에 딸려 있어 따로 보이지 않는다
  const visible = useMemo(() => runs.filter((r) => !r.plan_run_id), [runs])
  const currentRun = visible.find((r) => ACTIVE.includes(r.status))

  const filteredRuns = useMemo(() => {
    const statuses = FILTERS.find((f) => f.key === filter)?.statuses
    const q = search.trim().toLowerCase()
    return visible.filter((r) => {
      if (statuses && !statuses.includes(r.status)) return false
      if (!q) return true
      return (
        r.id.toLowerCase().includes(q) ||
        r.triggered_by.toLowerCase().includes(q) ||
        r.operation.toLowerCase().includes(q) ||
        !!r.vcs_metadata?.commit_message?.toLowerCase().includes(q) ||
        !!r.vcs_metadata?.sender_username?.toLowerCase().includes(q)
      )
    })
  }, [visible, filter, search])

  const counts = useMemo(() => {
    const result: Record<string, number> = {}
    for (const f of FILTERS) result[f.key] = visible.filter((r) => f.statuses.includes(r.status)).length
    return result
  }, [visible])

  if (loading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-28 w-full" />
        <Skeleton className="h-10 w-full" />
        {Array.from({ length: 5 }).map((_, i) => (
          <Skeleton key={i} className="h-14 w-full" />
        ))}
      </div>
    )
  }

  const from = total === 0 ? 0 : (page - 1) * PAGE_SIZE + 1
  const to = Math.min(page * PAGE_SIZE, total)

  return (
    <div className="flex flex-col gap-5">
      {currentRun && (
        <section aria-labelledby="runs-current" className="flex flex-col gap-4 rounded-card border bg-card px-[22px] py-5">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="flex min-w-0 flex-col gap-1">
              <div className="flex flex-wrap items-center gap-2.5">
                <h2 id="runs-current" className="text-[13px] font-semibold text-muted-foreground">진행 중인 Run</h2>
                <RunStatusBadge status={currentRun.status} label={runStatusLabel(currentRun)} />
              </div>
              <p className="text-[17px] font-semibold">{runTitle(currentRun)}</p>
              <p className="text-[13px] text-muted-foreground">
                <span className="font-mono">{currentRun.id}</span>{hasCommitTitle(currentRun) && ` · ${operationLabel(currentRun)}`} · {triggerLabel(currentRun)} ·{' '}
                {formatRelativeTime(currentRun.created_at)}
              </p>
            </div>
            <Button onClick={() => onSelectRun?.(currentRun.id)}>
              {currentRun.status === 'needs_confirmation' ? '검토하고 승인' : 'Run 보기'}
            </Button>
          </div>
          <RunStageList run={currentRun} />
        </section>
      )}

      <section aria-labelledby="runs-list" className="overflow-hidden rounded-card border bg-card">
        <div className="flex flex-col gap-3 px-5 py-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 id="runs-list" className="text-base font-semibold">
              Run 기록 <span className="font-medium text-muted-foreground">{total}</span>
            </h2>
            <label className="flex h-9 min-w-[220px] flex-[0_1_320px] items-center gap-2 rounded-lg border border-input bg-card px-3 text-muted-foreground">
              <Search className="h-4 w-4" strokeWidth={1.8} aria-hidden="true" />
              <input
                type="search"
                aria-label="Run 검색"
                placeholder="커밋 메시지, Run ID, 실행자로 찾기"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                className="min-w-0 flex-1 border-0 bg-transparent text-[13px] text-foreground outline-none"
              />
            </label>
          </div>
          <div role="group" aria-label="상태 필터" className="flex flex-wrap gap-1.5">
            <FilterChip pressed={filter === 'all'} onClick={() => setFilter('all')} count={visible.length}>
              전체
            </FilterChip>
            {FILTERS.map((f) => {
              if (counts[f.key] === 0) return null
              const meta = RUN_STATUS_META[f.statuses[0]]
              return (
                <FilterChip
                  key={f.key}
                  pressed={filter === f.key}
                  onClick={() => setFilter(f.key)}
                  dotClassName={TONE_CLASSES[meta.tone].dot}
                  count={counts[f.key]}
                >
                  {meta.label}
                </FilterChip>
              )
            })}
          </div>
        </div>

        {filteredRuns.length === 0 ? (
          <p className="border-t border-line-soft px-5 py-10 text-center text-sm text-muted-foreground dark:border-border">
            {visible.length === 0 ? '실행 기록이 없습니다.' : '검색 결과가 없습니다.'}
          </p>
        ) : (
          <ul>
            {filteredRuns.map((run) => {
              const meta = run.vcs_metadata
              const sha = meta?.commit_sha?.slice(0, 7)
              return (
                <li key={run.id} className="border-t border-line-soft dark:border-border">
                  <button
                    type="button"
                    onClick={() => onSelectRun?.(run.id)}
                    aria-current={selectedRunId === run.id ? 'true' : undefined}
                    className={cn(
                      'flex w-full flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3 text-left hover:bg-muted/60',
                      selectedRunId === run.id && 'bg-muted',
                    )}
                  >
                    <span className="flex w-24 flex-none flex-col items-start gap-1.5">
                      <RunStatusBadge status={run.status} label={runStatusLabel(run)} />
                      <RunRail
                        status={run.status}
                        operation={run.operation}
                        applyPhase={inApplyPhase(run)}
                        stoppedAt={run.status === 'cancelled' ? cancelledAt(run) : undefined}
                      />
                    </span>
                    <span className="flex min-w-0 flex-[1_1_260px] flex-col">
                      <span className="truncate font-medium">{runTitle(run)}</span>
                      <span className="flex flex-wrap items-center gap-x-1.5 font-mono text-xs text-muted-foreground">
                        <span>{run.id}</span>
                        {/* 제목이 결과(작업 이름 포함)면 작업 이름을 또 적지 않는다 */}
                        {hasCommitTitle(run) && (
                          <>
                            <span aria-hidden="true">·</span>
                            <span>{operationLabel(run)}</span>
                          </>
                        )}
                        {meta?.source_branch && (
                          <>
                            <span aria-hidden="true">·</span>
                            <span>
                              {meta.source_branch}
                              {sha && ` @ ${sha}`}
                            </span>
                          </>
                        )}
                        {!meta?.source_branch && sha && (
                          <>
                            <span aria-hidden="true">·</span>
                            <span>{sha}</span>
                          </>
                        )}
                      </span>
                    </span>
                    <ChangeCounts
                      add={run.plan_summary?.additions}
                      change={run.plan_summary?.changes}
                      destroy={run.plan_summary?.destructions}
                    />
                    <span className="w-36 flex-none text-right text-xs text-muted-foreground">
                      {triggerLabel(run)} · {formatRelativeTime(run.created_at)}
                    </span>
                  </button>
                </li>
              )
            })}
          </ul>
        )}

        {total > 0 && (
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-t border-line-soft px-5 py-3 text-[13px] text-muted-foreground dark:border-border">
            <span>
              {from}–{to} / {total}
            </span>
            {totalPages > 1 && (
              <div className="flex gap-1.5">
                <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => onPageChange(page - 1)}>
                  이전
                </Button>
                <Button variant="outline" size="sm" disabled={page >= totalPages} onClick={() => onPageChange(page + 1)}>
                  다음
                </Button>
              </div>
            )}
          </div>
        )}
      </section>
    </div>
  )
}
