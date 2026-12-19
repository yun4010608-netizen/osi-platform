import { StatCard } from '@/components/osi/StatCard'
import { formatRelativeTime } from '@/lib/format'
import type { Run, Workspace } from '@/types'

interface StatsOverviewProps {
  workspaces: Workspace[]
  /** 전체 워크스페이스 수 (서버 기준). 미지정 시 로드된 목록 길이 사용 */
  total?: number
  /** 최근 Run (개요가 불러온 범위) */
  runs: Run[]
  /** 아직 받지 못했거나 받지 못한 동안은 수를 "—" 로 둔다 (0 이나 "모두 정상"이라고 말하지 않는다) */
  runsKnown?: boolean
  workspacesKnown?: boolean
}

/** 개요 주요 지표. 최근 Run 은 불러온 범위 안에서만 센다 (그 범위를 문구로 밝힌다). */
export function StatsOverview({ workspaces, total, runs, runsKnown = true, workspacesKnown = true }: StatsOverviewProps) {
  const active = runs.filter((r) => r.status === 'running' || r.status === 'applying').length
  const queued = runs.filter((r) => r.status === 'queued' || r.status === 'pending').length
  const waiting = runs
    .filter((r) => r.status === 'needs_confirmation')
    .sort((a, b) => a.created_at.localeCompare(b.created_at))
  const completed = runs.filter((r) => r.status === 'completed').length
  const failed = runs.filter((r) => r.status === 'failed').length
  const finished = completed + failed
  const rate = finished > 0 ? `${((completed / finished) * 100).toFixed(1)}%` : '—'
  const workspaceTotal = total ?? workspaces.length
  const failedWorkspaces = workspaces.filter((w) => w.current_status === 'failed').length

  const unknown = '—'
  return (
    <section aria-label="주요 지표" className="grid grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3">
      <StatCard
        label="실행 중인 Run"
        value={runsKnown ? active : unknown}
        hint={runsKnown ? `대기 ${queued}` : '불러오지 못함'}
        to="/workspaces?status=running"
      />
      <StatCard
        label="승인 대기"
        value={runsKnown ? waiting.length : unknown}
        tone={runsKnown && waiting.length > 0 ? 'warning' : 'default'}
        hint={
          !runsKnown
            ? '불러오지 못함'
            : waiting.length > 0
              ? `가장 오래된 요청 ${formatRelativeTime(waiting[0].created_at)}`
              : '기다리는 요청 없음'
        }
        to="/workspaces?status=needs_confirmation"
      />
      <StatCard
        label="최근 Run 성공률"
        value={runsKnown ? rate : unknown}
        hint={runsKnown ? `${completed} 완료 · ${failed} 실패 (최근 ${runs.length}개)` : '불러오지 못함'}
      />
      <StatCard
        label="워크스페이스"
        value={workspacesKnown ? workspaceTotal : unknown}
        // 전체 수는 문제가 아니다: 빨간색은 실패한 워크스페이스 수에만
        hintTone={workspacesKnown && failedWorkspaces > 0 ? 'danger' : 'default'}
        hint={!workspacesKnown ? '불러오지 못함' : failedWorkspaces > 0 ? `마지막 Run 실패 ${failedWorkspaces}` : '모두 정상'}
        to={workspacesKnown && failedWorkspaces > 0 ? '/workspaces?status=failed' : '/workspaces'}
      />
    </section>
  )
}
