import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ResourceChangeCard } from './ResourceChangeCard'
import type { PlanSummary, ResourceChange } from '@/types'

const ACTION_ORDER: Record<ResourceChange['action'], number> = {
  create: 0,
  update: 1,
  delete: 2,
  replace: 3,
  'no-op': 4,
}

interface PlanVisualizerProps {
  planSummary: PlanSummary | null | undefined
}

/** Plan 결과 시각화 */
export function PlanVisualizer({ planSummary }: PlanVisualizerProps) {
  if (!planSummary) {
    return (
      <Card>
        <CardContent className="py-8 text-center text-sm text-muted-foreground">
          Plan 결과가 없습니다.
        </CardContent>
      </Card>
    )
  }

  const sortedResources = [...(planSummary.resources ?? [])].sort(
    (a, b) => ACTION_ORDER[a.action] - ACTION_ORDER[b.action],
  )

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Plan 요약</CardTitle>
        </CardHeader>
        <CardContent>
          <div className="flex gap-4 text-sm">
            <span className="flex items-center gap-1.5">
              <span className="h-3 w-3 rounded-full bg-green-500" />
              추가: {planSummary.additions}
            </span>
            <span className="flex items-center gap-1.5">
              <span className="h-3 w-3 rounded-full bg-amber-500" />
              변경: {planSummary.changes}
            </span>
            <span className="flex items-center gap-1.5">
              <span className="h-3 w-3 rounded-full bg-red-500" />
              삭제: {planSummary.destructions}
            </span>
          </div>
        </CardContent>
      </Card>

      {sortedResources.length > 0 && (
        <div className="space-y-2">
          {sortedResources.map((change) => (
            <ResourceChangeCard key={change.address} change={change} />
          ))}
        </div>
      )}
    </div>
  )
}
