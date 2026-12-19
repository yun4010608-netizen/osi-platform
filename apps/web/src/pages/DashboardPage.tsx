import { Link } from 'react-router-dom'
import { CreateWorkspaceButton } from '@/components/workspace/CreateWorkspaceButton'
import { Button, buttonVariants } from '@/components/ui/button'
import { PageHeader } from '@/components/osi/PageHeader'
import { useWorkspaces } from '@/hooks/useWorkspaces'
import { useRuns } from '@/hooks/useRuns'
import { useOrganization } from '@/hooks/useOrganization'
import { StatsOverview } from '@/components/dashboard/StatsOverview'
import { AttentionRuns } from '@/components/dashboard/AttentionRuns'
import { RecentActivity } from '@/components/dashboard/RecentActivity'
import { QueueCard } from '@/components/dashboard/QueueCard'
import { PlatformHealthCard } from '@/components/dashboard/PlatformHealthCard'

/** 개요: 지표 · 확인이 필요한 Run · 최근 Run · 실행 큐 · 플랫폼 상태 */
export default function DashboardPage() {
  // 통계가 전체 워크스페이스의 최신 상태를 반영하도록 최대 한도(100)로 조회
  const ws = useWorkspaces({ pageSize: 100 })
  // 최근 Run 40개 (표는 페이지로 나눈다)
  const { runs, loading: runsLoading, error: runsError, refetch: refetchRuns } = useRuns(undefined, 1, 40)
  const { org } = useOrganization()
  // 받기 전이나 받지 못했을 때 0 · "모두 정상"을 보이지 않는다 (운영자의 첫 화면이 거짓 안심을 주지 않게)
  const workspacesKnown = !ws.loading && !ws.error
  const runsKnown = !runsLoading && !runsError
  const failed = !!ws.error || !!runsError

  return (
    <div className="flex flex-col gap-7">
      <PageHeader
        title="개요"
        description={`${org ? `${org.name} 조직의 ` : ''}인프라 변경 현황${workspacesKnown ? ` · 워크스페이스 ${ws.total}개` : ''}`}
        actions={
          <>
            <Link to="/workspaces" className={buttonVariants({ variant: 'outline' })}>
              워크스페이스 보기
            </Link>
            <CreateWorkspaceButton />
          </>
        }
      />

      {failed && (
        <div role="alert" className="flex flex-wrap items-center justify-between gap-3 rounded-card border border-danger-line bg-danger-bg px-5 py-3.5 text-[13.5px] text-danger">
          <span>
            {ws.error && runsError ? '워크스페이스와 Run' : ws.error ? '워크스페이스' : 'Run'} 목록을 불러오지 못했습니다. 아래 수는
            비어 있거나 오래됐을 수 있습니다.
          </span>
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              if (ws.error) void ws.refetch()
              if (runsError) void refetchRuns()
            }}
          >
            다시 불러오기
          </Button>
        </div>
      )}

      <StatsOverview workspaces={ws.workspaces} total={ws.total} runs={runs} runsKnown={runsKnown} workspacesKnown={workspacesKnown} />

      <AttentionRuns runs={runs} loading={runsLoading} failed={!!runsError} />

      <div className="flex flex-wrap items-start gap-5">
        <RecentActivity runs={runs} loading={runsLoading} />
        <div className="flex min-w-0 flex-[1_1_300px] flex-col gap-5">
          <QueueCard />
          <PlatformHealthCard />
        </div>
      </div>
    </div>
  )
}
