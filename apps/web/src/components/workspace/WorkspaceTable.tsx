import { Link } from 'react-router-dom'
import { Lock } from 'lucide-react'
import { Skeleton } from '@/components/ui/skeleton'
import { RunRail } from '@/components/osi/RunRail'
import { RunStatusBadge } from '@/components/run/RunStatusBadge'
import { formatRelativeTime } from '@/lib/format'
import { workspaceSource } from '@/lib/workspace-display'
import type { Workspace, WorkspaceLatestRun } from '@/types'
import { cn } from '@/lib/utils'

/** 최근 Run 의 변경 수: +추가 ~변경 −삭제. 끝난 plan 에 변경이 없으면 "변경 없음". */
function ChangeSummary({ run }: { run?: WorkspaceLatestRun | null }) {
  if (!run) return <span className="text-muted-foreground">—</span>
  const { resources_to_add: add, resources_to_change: change, resources_to_destroy: destroy } = run
  if (add + change + destroy === 0) {
    return run.status === 'completed' ? (
      <span className="text-muted-foreground">변경 없음</span>
    ) : (
      <span className="text-muted-foreground">—</span>
    )
  }
  return (
    <span className="inline-flex gap-1.5 font-mono text-xs" aria-label={`추가 ${add}, 변경 ${change}, 삭제 ${destroy}`}>
      <span className="text-success">+{add}</span>
      <span className="text-warning">~{change}</span>
      <span className="text-danger">−{destroy}</span>
    </span>
  )
}

interface WorkspaceTableProps {
  workspaces: Workspace[]
  loading: boolean
  /** 비었을 때 문구 */
  emptyText: string
  /** 프로젝트 열을 보인다 (프로젝트 화면 안에서는 끈다) */
  showProject?: boolean
}

/** 워크스페이스 표: 이름 · 출처 · (프로젝트) · 최근 Run · 변경 · 태그 · OpenTofu · 최근 활동 */
export function WorkspaceTable({ workspaces, loading, emptyText, showProject = true }: WorkspaceTableProps) {
  const columns = showProject ? 7 : 6
  return (
    <div className="relative overflow-x-auto">
      {/* 좁은 화면은 이름·최근 Run·최근 활동만 (상태가 화면 밖으로 밀리지 않게) */}
      <table className="w-full border-collapse text-[13px] md:min-w-[860px]">
        <thead>
          <tr className="whitespace-nowrap bg-muted text-left text-xs text-muted-foreground">
            <th scope="col" className="px-5 py-2.5 font-medium">워크스페이스</th>
            {showProject && <th scope="col" className="hidden px-3 py-2.5 font-medium md:table-cell">프로젝트</th>}
            <th scope="col" className="px-3 py-2.5 font-medium">최근 Run</th>
            <th scope="col" className="hidden px-3 py-2.5 font-medium md:table-cell">변경</th>
            <th scope="col" className="hidden px-3 py-2.5 font-medium md:table-cell">태그</th>
            <th scope="col" className="hidden px-3 py-2.5 font-medium md:table-cell">OpenTofu</th>
            <th scope="col" className="px-5 py-2.5 text-right font-medium">최근 활동</th>
          </tr>
        </thead>
        <tbody>
          {loading && workspaces.length === 0 ? (
            Array.from({ length: 5 }).map((_, i) => (
              <tr key={i} className="border-t border-line-soft dark:border-border">
                <td colSpan={columns} className="px-5 py-3">
                  <Skeleton className="h-9 w-full" />
                </td>
              </tr>
            ))
          ) : workspaces.length === 0 ? (
            <tr className="border-t border-line-soft dark:border-border">
              <td colSpan={columns} className="px-5 py-12 text-center text-sm text-muted-foreground">
                {emptyText}
              </td>
            </tr>
          ) : (
            workspaces.map((ws) => (
              <tr key={ws.id} className="border-t border-line-soft hover:bg-muted/60 dark:border-border">
                <td className="px-5 py-3.5">
                  <Link to={`/workspaces/${ws.id}`} className="flex flex-col gap-0.5 text-foreground">
                    <span className="inline-flex items-center gap-1.5 font-semibold">
                      {ws.name}
                      {ws.locked && (
                        <Lock role="img" aria-label="잠김" className="h-3.5 w-3.5 text-warning" strokeWidth={2.2} />
                      )}
                    </span>
                    <span className={cn('text-xs text-muted-foreground', ws.vcs_repo_url && 'font-mono')}>{workspaceSource(ws)}</span>
                  </Link>
                </td>
                {showProject && (
                  <td className="hidden px-3 py-3.5 text-ink-2 dark:text-muted-foreground md:table-cell">{ws.project_name || '—'}</td>
                )}
                <td className="px-3 py-3.5">
                  {ws.current_status ? (
                    <span className="flex items-center gap-2.5">
                      <RunStatusBadge status={ws.current_status} />
                      <RunRail status={ws.current_status} className="hidden md:flex" />
                    </span>
                  ) : (
                    <span className="text-muted-foreground">실행 기록 없음</span>
                  )}
                </td>
                <td className="hidden px-3 py-3.5 md:table-cell">
                  <ChangeSummary run={ws.latest_run} />
                </td>
                <td className="hidden px-3 py-3.5 md:table-cell">
                  {ws.tags && ws.tags.length > 0 ? (
                    <span className="flex flex-wrap gap-1">
                      {ws.tags.map((tag) => (
                        <span key={tag} className="rounded-badge bg-secondary px-1.5 py-0.5 text-xs text-ink-2 dark:text-muted-foreground">
                          {tag}
                        </span>
                      ))}
                    </span>
                  ) : (
                    <span className="text-muted-foreground">—</span>
                  )}
                </td>
                <td className="hidden px-3 py-3.5 font-mono text-ink-2 dark:text-muted-foreground md:table-cell">{ws.opentofu_version || '—'}</td>
                <td className="whitespace-nowrap px-5 py-3.5 text-right text-muted-foreground">
                  {formatRelativeTime(ws.updated_at || ws.created_at)}
                </td>
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  )
}
