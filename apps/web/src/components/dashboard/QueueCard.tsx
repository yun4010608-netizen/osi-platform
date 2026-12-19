import { useEffect, useState } from 'react'
import { runApi } from '@/services/run-api'
import { cn } from '@/lib/utils'

interface QueueStatus {
  active_count: number
  max_concurrent: number
  total_queued: number
  pending_workspaces: Record<string, string>
}

/** 실행 큐: 동시 실행 슬롯과 대기 수. 조회 권한이 없거나 실패하면 그리지 않는다. */
export function QueueCard() {
  const [status, setStatus] = useState<QueueStatus | null>(null)

  useEffect(() => {
    let cancelled = false
    const load = () =>
      runApi
        .getQueueStatus()
        .then(({ data }) => { if (!cancelled) setStatus(data) })
        .catch(() => { if (!cancelled) setStatus(null) })
    load()
    const timer = setInterval(load, 15_000)
    return () => {
      cancelled = true
      clearInterval(timer)
    }
  }, [])

  if (!status) return null
  const slots = Math.max(status.max_concurrent, 1)
  const pending = Object.keys(status.pending_workspaces ?? {}).length

  return (
    <section aria-labelledby="queue" className="flex flex-col gap-3.5 rounded-card border bg-card px-5 py-[18px]">
      <div className="flex items-center justify-between">
        <h2 id="queue" className="text-base font-semibold">실행 큐</h2>
        <span className="font-mono text-xs text-muted-foreground">
          {status.active_count} / {status.max_concurrent} 슬롯
        </span>
      </div>
      <div aria-hidden="true" className="grid gap-1" style={{ gridTemplateColumns: `repeat(${Math.min(slots, 20)}, minmax(0, 1fr))` }}>
        {Array.from({ length: Math.min(slots, 20) }).map((_, i) => (
          <span key={i} className={cn('h-2 rounded-[3px]', i < status.active_count ? 'bg-info' : 'bg-line dark:bg-rail-line')} />
        ))}
      </div>
      <dl className="grid grid-cols-[1fr_auto] gap-y-2 text-[13px]">
        <dt className="text-muted-foreground">큐에서 기다리는 Run</dt>
        <dd className="text-right font-mono">{status.total_queued}</dd>
        <dt className="text-muted-foreground">승인을 기다리는 워크스페이스</dt>
        <dd className={cn('text-right font-mono', pending > 0 && 'text-warning')}>{pending}</dd>
      </dl>
    </section>
  )
}
