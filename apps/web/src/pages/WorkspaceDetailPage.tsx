import { useState } from 'react'
import { useParams, useSearchParams } from 'react-router-dom'
import { useSetBreadcrumbs } from '@/contexts/BreadcrumbContext'
import { AlertCircle } from 'lucide-react'
import { Skeleton } from '@/components/ui/skeleton'
import { useWorkspace } from '@/hooks/useWorkspaces'
import { useRuns } from '@/hooks/useRuns'
import { WorkspaceHeader } from '@/components/workspace/WorkspaceHeader'
import { WorkspaceOverview } from '@/components/workspace/WorkspaceOverview'
import { RunHistory } from '@/components/workspace/RunHistory'
import { RunInlineDetail } from '@/components/workspace/RunInlineDetail'
import { WorkspaceStates } from '@/components/workspace/WorkspaceStates'
import { VariableList } from '@/components/workspace/VariableList'
import { WorkspaceSettings } from '@/components/workspace/WorkspaceSettings'
import type { WorkspaceTab } from '@/types'

const VALID_TABS: WorkspaceTab[] = ['overview', 'runs', 'states', 'variables', 'settings']

/** 워크스페이스 상세 페이지 */
export default function WorkspaceDetailPage() {
  const { id } = useParams<{ id: string }>()
  const [searchParams, setSearchParams] = useSearchParams()
  const { workspace, loading: wsLoading, error: wsError } = useWorkspace(id)
  const [runPage, setRunPage] = useState(1)
  const { runs, total: runTotal, totalPages: runTotalPages, loading: runsLoading, refetch: refetchRuns } = useRuns(id, runPage)

  // 예전 주소·흔한 오타(?tab=state)도 State 탭으로
  const rawTab = searchParams.get('tab')
  const tabParam = (rawTab === 'state' ? 'states' : rawTab) as WorkspaceTab | null
  const currentTab: WorkspaceTab = tabParam && VALID_TABS.includes(tabParam) ? tabParam : 'overview'
  const selectedRunId = searchParams.get('run') || null
  const validRunId = selectedRunId && selectedRunId !== 'undefined' ? selectedRunId : null

  // 상단 경로: 워크스페이스 › 이름 › Run ID
  useSetBreadcrumbs(
    workspace
      ? [
          { label: '워크스페이스', to: '/workspaces' },
          { label: workspace.name, to: `/workspaces/${workspace.id}` },
          ...(currentTab === 'runs' && validRunId ? [{ label: validRunId, mono: true }] : []),
        ]
      : null,
  )

  const handleSelectRun = (runId: string) => {
    setSearchParams({ tab: 'runs', run: runId }, { replace: true })
  }

  const handleBackToList = () => {
    setSearchParams({ tab: 'runs' }, { replace: true })
  }

  if (wsLoading) {
    return (
      <div className="space-y-7">
        <div className="space-y-2">
          <Skeleton className="h-8 w-64" />
          <Skeleton className="h-4 w-96" />
        </div>
        <Skeleton className="h-10 w-80" />
        <Skeleton className="h-48 w-full" />
      </div>
    )
  }

  if (wsError || !workspace) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 p-12 text-muted-foreground">
        <AlertCircle className="h-8 w-8" />
        <p className="text-sm">{wsError || '워크스페이스를 찾을 수 없습니다.'}</p>
      </div>
    )
  }

  return (
    <div className="space-y-7">
      <WorkspaceHeader workspace={workspace} currentTab={currentTab} onRunCreated={refetchRuns} />

      {currentTab === 'overview' && <WorkspaceOverview workspace={workspace} />}
      {currentTab === 'runs' && (
        validRunId ? (
          <RunInlineDetail
            runId={validRunId}
            onBack={handleBackToList}
            onRunUpdated={refetchRuns}
            onOpenRun={handleSelectRun}
            workspace={workspace}
          />
        ) : (
          <RunHistory
            runs={runs}
            loading={runsLoading}
            total={runTotal}
            page={runPage}
            totalPages={runTotalPages}
            onPageChange={setRunPage}
            onSelectRun={handleSelectRun}
          />
        )
      )}
      {currentTab === 'states' && <WorkspaceStates workspaceId={workspace.id} />}
      {currentTab === 'variables' && <VariableList workspaceId={workspace.id} projectId={workspace.project_id} />}
      {currentTab === 'settings' && <WorkspaceSettings workspace={workspace} />}
    </div>
  )
}
