import { useEffect } from 'react'
import { useParams, useNavigate } from 'react-router-dom'
import { useRun } from '@/hooks/useRuns'
import { Skeleton } from '@/components/ui/skeleton'

/**
 * Run 상세 페이지 — 워크스페이스 인라인 뷰로 리다이렉트.
 *
 * /runs/:id 로 직접 접근하면 해당 Run의 workspace_id를 조회한 뒤
 * /workspaces/:wsId?tab=runs&run=:runId 로 리다이렉트한다.
 * 이렇게 하면 워크스페이스 사이드바가 유지된다.
 */
export default function RunDetailPage() {
  const { id } = useParams<{ id: string }>()
  const { run, loading, error } = useRun(id)
  const navigate = useNavigate()

  useEffect(() => {
    if (run) {
      navigate(`/workspaces/${run.workspace_id}?tab=runs&run=${run.id}`, { replace: true })
    }
  }, [run, navigate])

  if (loading) {
    return (
      <div className="space-y-4 p-6">
        {/* Run 을 찾은 뒤 그 워크스페이스의 Run 화면으로 옮긴다 */}
        <p role="status" className="text-[13px] text-muted-foreground">Run 을 여는 중…</p>
        <Skeleton className="h-8 w-64" />
        <Skeleton className="h-4 w-48" />
        <Skeleton className="h-64 w-full" />
      </div>
    )
  }

  if (error) {
    return (
      <div>
        <p className="text-sm text-destructive">{error || 'Run을 찾을 수 없습니다.'}</p>
      </div>
    )
  }

  return null
}
