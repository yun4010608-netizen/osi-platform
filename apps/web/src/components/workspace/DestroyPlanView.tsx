import { Badge } from '@/components/ui/badge'
import type { PlanSummary } from '@/types'

interface DestroyPlanViewProps {
  planSummary: PlanSummary
  targetResources?: string[]
}

/** Destroy plan 결과 표시 (삭제 대상 빨간색 강조) */
export function DestroyPlanView({ planSummary, targetResources }: DestroyPlanViewProps) {
  const targetSet = new Set(targetResources ?? [])

  return (
    <div className="space-y-4">
      <div className="flex items-center gap-4 text-sm">
        <span className="text-green-600 dark:text-green-400 font-mono">+{planSummary.additions}</span>
        <span className="text-yellow-600 dark:text-yellow-400 font-mono">~{planSummary.changes}</span>
        <span className="text-red-600 dark:text-red-400 font-mono">-{planSummary.destructions}</span>
      </div>

      {planSummary.resources && planSummary.resources.length > 0 && (
        <div className="rounded-md border">
          {planSummary.resources.map(r => {
            const isTarget = targetSet.size === 0 || targetSet.has(r.address)
            const isDestroy = r.action === 'delete' || r.action === 'replace'

            return (
              <div
                key={r.address}
                className={`flex items-center gap-3 border-b px-4 py-2 text-sm last:border-0 ${
                  isDestroy && isTarget
                    ? 'bg-red-50 dark:bg-red-950/30'
                    : ''
                }`}
              >
                <Badge
                  variant={isDestroy ? 'destructive' : 'outline'}
                  className="text-xs"
                >
                  {r.action}
                </Badge>
                <span
                  className={`font-mono text-xs ${
                    isDestroy && isTarget
                      ? 'text-red-600 dark:text-red-400 font-semibold'
                      : ''
                  }`}
                >
                  {r.address}
                </span>
                <span className="text-xs text-muted-foreground">{r.type}</span>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
