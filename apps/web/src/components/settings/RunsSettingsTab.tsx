import { useCallback, useEffect, useState } from 'react'
import { Ban, Loader2, RefreshCw, RotateCcw } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ConfirmDialog } from '@/components/osi/ConfirmDialog'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useToast } from '@/hooks/use-toast'
import { cn } from '@/lib/utils'
import { orgApi } from '@/services/org-api'
import { runApi } from '@/services/run-api'
import type { RuntimeSettings } from '@/types'
import { getApiErrorMessage, getApiErrorStatus } from '@/utils/api-error'

interface QueueStatus {
  active_runs: string[]
  active_count: number
  total_queued: number
  max_concurrent: number
  workspace_queues: Record<string, string[]>
  pending_workspaces: Record<string, string>
}

const DEFAULTS: RuntimeSettings = {
  max_concurrent_runs: 10,
  container_cpu_request: 1,
  container_cpu_limit: 2,
  container_memory_request_mb: 512,
  container_memory_limit_mb: 4096,
  execution_timeout_seconds: 7200,
}

interface FieldSpec {
  key: keyof RuntimeSettings
  id: string
  label: string
  hint: string
  min: (f: RuntimeSettings) => number
  max: (f: RuntimeSettings) => number
  step: number
}

const FIELDS: FieldSpec[] = [
  { key: 'max_concurrent_runs', id: 'max-concurrent', label: '최대 동시 실행 수', hint: '동시에 실행할 수 있는 Run 수 (1~50)', min: () => 1, max: () => 50, step: 1 },
  { key: 'execution_timeout_seconds', id: 'timeout', label: '실행 제한 시간 (초)', hint: '300~14400초, 기본 7200초 = 2시간', min: () => 300, max: () => 14400, step: 300 },
  { key: 'container_cpu_request', id: 'cpu-request', label: '최소 CPU (코어)', hint: 'Run 컨테이너에 보장하는 CPU (0.5~최대 CPU)', min: () => 0.5, max: (f) => f.container_cpu_limit, step: 0.5 },
  { key: 'container_cpu_limit', id: 'cpu-limit', label: '최대 CPU (코어)', hint: 'Run 컨테이너 CPU 상한 (최소 CPU~8)', min: (f) => f.container_cpu_request || 0.5, max: () => 8, step: 0.5 },
  { key: 'container_memory_request_mb', id: 'memory-request', label: '최소 메모리 (MB)', hint: 'Run 컨테이너에 보장하는 메모리 (256~최대 메모리)', min: () => 256, max: (f) => f.container_memory_limit_mb, step: 256 },
  { key: 'container_memory_limit_mb', id: 'memory-limit', label: '최대 메모리 (MB)', hint: 'Run 컨테이너 메모리 상한 (최소 메모리~16384)', min: (f) => f.container_memory_request_mb || 256, max: () => 16384, step: 256 },
]

/**
 * 실행 런타임: 조직 전체 Run 리소스 · 동시성(바꾸기는 관리자만), 실행 큐(보기 · 초기화는 operator 이상,
 * 전체 취소는 관리자만). 서버 가드와 같은 기준으로 컨트롤을 숨긴다.
 */
export function RunsSettingsTab() {
  const { toast } = useToast()
  const { userRole } = useOsiAuth()
  const isAdmin = userRole === 'administrator'
  const canOperate = userRole === 'administrator' || userRole === 'operator'

  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [form, setForm] = useState<RuntimeSettings>(DEFAULTS)
  const [loadError, setLoadError] = useState<string | null>(null)

  const [queueStatus, setQueueStatus] = useState<QueueStatus | null>(null)
  const [queueError, setQueueError] = useState<string | null>(null)
  const [queueLoading, setQueueLoading] = useState(true)
  const [resetting, setResetting] = useState(false)
  const [cancelling, setCancelling] = useState(false)
  const [confirm, setConfirm] = useState<'reset' | 'cancel' | null>(null)

  const fetchSettings = useCallback(async () => {
    setLoading(true)
    try {
      const { data } = await orgApi.getRuntimeSettings()
      setForm(data)
      setLoadError(null)
    } catch (e: unknown) {
      setForm(DEFAULTS)
      setLoadError(getApiErrorMessage(e, '런타임 설정을 불러오지 못해 기본값을 보여 줍니다.'))
    } finally {
      setLoading(false)
    }
  }, [])

  const fetchQueueStatus = useCallback(async () => {
    if (!canOperate) {
      setQueueLoading(false)
      return
    }
    setQueueLoading(true)
    try {
      const { data } = await runApi.getQueueStatus()
      setQueueStatus(data)
      setQueueError(null)
    } catch (e: unknown) {
      setQueueStatus(null)
      setQueueError(
        getApiErrorStatus(e) === 403 ? '큐 상태를 볼 권한이 없습니다.' : getApiErrorMessage(e, '큐 상태를 조회할 수 없습니다.'),
      )
    } finally {
      setQueueLoading(false)
    }
  }, [canOperate])

  useEffect(() => { fetchSettings() }, [fetchSettings])
  useEffect(() => { fetchQueueStatus() }, [fetchQueueStatus])

  const handleResetActive = async () => {
    setResetting(true)
    try {
      const { data } = await runApi.resetActiveRuns()
      toast({ title: `실행 중 표시를 초기화했습니다 (${data.removed_count}개)` })
      setConfirm(null)
      await fetchQueueStatus()
    } catch (e: unknown) {
      toast({ variant: 'destructive', title: '초기화 실패', description: getApiErrorMessage(e, '실행 중 표시를 초기화할 수 없습니다.') })
    } finally {
      setResetting(false)
    }
  }

  const handleCancelAll = async () => {
    setCancelling(true)
    try {
      const { data } = await runApi.cancelAllRuns()
      toast({
        title: '모든 Run 취소 완료',
        description: `취소 ${data.cancelled_count}건 · 파드 정리 ${data.cleaned_pods}개 · 대기열 ${data.purged_messages}건 비움`,
      })
      setConfirm(null)
      await fetchQueueStatus()
    } catch (e: unknown) {
      toast({ variant: 'destructive', title: '전체 취소 실패', description: getApiErrorMessage(e, '모든 Run을 취소할 수 없습니다.') })
    } finally {
      setCancelling(false)
    }
  }

  const handleSave = async () => {
    setSaving(true)
    try {
      const { data } = await orgApi.updateRuntimeSettings(form)
      setForm(data)
      toast({ title: '런타임 설정이 저장되었습니다.' })
    } catch (e: unknown) {
      toast({ variant: 'destructive', title: '저장 실패', description: getApiErrorMessage(e, '설정을 저장할 수 없습니다.') })
    } finally {
      setSaving(false)
    }
  }

  if (loading) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
      </div>
    )
  }

  const queued = Object.entries(queueStatus?.workspace_queues ?? {}).flatMap(([wsId, runIds]) => runIds.map((runId) => ({ runId, wsId })))
  const slots = Math.min(Math.max(queueStatus?.max_concurrent ?? 1, 1), 20)
  const full = !!queueStatus && queueStatus.active_count >= queueStatus.max_concurrent

  return (
    <div className="flex flex-col gap-5">
      <section aria-labelledby="runtime-h" className="rounded-card border bg-card p-5">
        <div className="mb-4 flex flex-col gap-0.5">
          <h2 id="runtime-h" className="text-base font-semibold">Run 리소스 · 동시성</h2>
          <span className="text-xs text-muted-foreground">
            조직 전체 Run 에 적용됩니다. {isAdmin ? '' : '바꾸기는 관리자만 할 수 있습니다.'}
          </span>
        </div>
        {loadError && <p className="mb-3 text-[13px] text-warning">{loadError}</p>}
        <div className="grid gap-4 md:grid-cols-2">
          {FIELDS.map((f) => (
            <div key={f.key} className="flex flex-col gap-1.5">
              <Label htmlFor={f.id}>{f.label}</Label>
              <Input
                id={f.id}
                type="number"
                min={f.min(form)}
                max={f.max(form)}
                step={f.step}
                value={form[f.key]}
                disabled={!isAdmin || saving}
                onChange={(e) => setForm((prev) => ({ ...prev, [f.key]: Number(e.target.value) }))}
                className="tabular max-w-xs"
              />
              <p className="text-xs text-muted-foreground">{f.hint}</p>
            </div>
          ))}
        </div>
        {isAdmin && (
          <div className="mt-5 flex justify-end">
            <Button onClick={handleSave} disabled={saving}>
              {saving && <Loader2 className="h-4 w-4 animate-spin" />}
              런타임 설정 저장
            </Button>
          </div>
        )}
      </section>

      <section aria-labelledby="queue-h" className="rounded-card border bg-card p-5">
        <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
          <div className="flex flex-col gap-0.5">
            <h2 id="queue-h" className="text-base font-semibold">실행 큐</h2>
            <span className="text-xs text-muted-foreground">
              실행 중으로 등록된 Run 이 끝났는데도 남아 있으면 새 Run 이 큐에서 나오지 못합니다.
            </span>
          </div>
          {canOperate && (
            <Button variant="outline" size="sm" onClick={fetchQueueStatus} disabled={queueLoading}>
              <RefreshCw className={cn('h-4 w-4', queueLoading && 'animate-spin')} />
              새로고침
            </Button>
          )}
        </div>

        {!canOperate ? (
          <p className="text-[13px] text-muted-foreground">큐 상태는 operator 이상만 볼 수 있습니다.</p>
        ) : queueLoading && !queueStatus ? (
          <p className="flex items-center gap-2 text-[13px] text-muted-foreground">
            <Loader2 className="h-4 w-4 animate-spin" /> 큐 상태 조회 중...
          </p>
        ) : queueStatus ? (
          <div className="flex flex-col gap-4">
            <div className="flex flex-col gap-2">
              <span className="font-mono text-xs text-muted-foreground">
                {queueStatus.active_count} / {queueStatus.max_concurrent} 슬롯
              </span>
              <div aria-hidden="true" className="grid gap-1" style={{ gridTemplateColumns: `repeat(${slots}, minmax(0, 1fr))` }}>
                {Array.from({ length: slots }).map((_, i) => (
                  <span key={i} className={cn('h-2 rounded-[3px]', i < queueStatus.active_count ? (full ? 'bg-danger' : 'bg-info') : 'bg-line dark:bg-rail-line')} />
                ))}
              </div>
            </div>
            <dl className="grid grid-cols-[repeat(auto-fit,minmax(min(160px,100%),1fr))] gap-3 text-[13px]">
              <div className="flex flex-col gap-0.5 rounded-inner bg-muted px-3 py-2">
                <dt className="text-muted-foreground">실행 중</dt>
                <dd className="tabular text-lg font-semibold">{queueStatus.active_count}</dd>
              </div>
              <div className="flex flex-col gap-0.5 rounded-inner bg-muted px-3 py-2">
                <dt className="text-muted-foreground">큐에서 기다림</dt>
                <dd className="tabular text-lg font-semibold">{queueStatus.total_queued}</dd>
              </div>
              <div className="flex flex-col gap-0.5 rounded-inner bg-muted px-3 py-2">
                <dt className="text-muted-foreground">승인 대기 워크스페이스</dt>
                <dd className="tabular text-lg font-semibold">{Object.keys(queueStatus.pending_workspaces ?? {}).length}</dd>
              </div>
            </dl>

            {full && (
              <p role="alert" className="text-[13px] text-danger">
                동시 실행 한도에 닿아 새 Run 이 큐에서 나오지 않습니다. 끝난 Run 이 실행 중으로 남아 있다면 실행 중 표시를 초기화하세요.
              </p>
            )}

            {(queueStatus.active_runs.length > 0 || queued.length > 0) && (
              <div className="overflow-x-auto rounded-inner border">
                <table className="w-full border-collapse text-[13px]">
                  <thead>
                    <tr className="bg-muted text-left text-xs text-muted-foreground">
                      <th scope="col" className="px-4 py-2 font-medium">Run ID</th>
                      <th scope="col" className="px-4 py-2 font-medium">상태</th>
                      <th scope="col" className="px-4 py-2 font-medium">워크스페이스 ID</th>
                    </tr>
                  </thead>
                  <tbody>
                    {queueStatus.active_runs.map((runId) => (
                      <tr key={`a-${runId}`} className="border-t border-line-soft dark:border-border">
                        <td className="px-4 py-2 font-mono text-xs">{runId}</td>
                        <td className="px-4 py-2 text-info">실행 중</td>
                        <td className="px-4 py-2 text-muted-foreground">—</td>
                      </tr>
                    ))}
                    {queued.map(({ runId, wsId }) => (
                      <tr key={`q-${runId}`} className="border-t border-line-soft dark:border-border">
                        <td className="px-4 py-2 font-mono text-xs">{runId}</td>
                        <td className="px-4 py-2 text-neutral">큐에서 기다림</td>
                        <td className="px-4 py-2 font-mono text-xs">{wsId}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            <div className="flex flex-wrap gap-2">
              <Button variant="dangerOutline" size="sm" onClick={() => setConfirm('reset')} disabled={resetting || queueStatus.active_count === 0}>
                <RotateCcw className="h-4 w-4" />
                실행 중 표시 초기화
              </Button>
              {isAdmin && (
                <Button
                  variant="destructive"
                  size="sm"
                  onClick={() => setConfirm('cancel')}
                  disabled={cancelling || (queueStatus.active_count === 0 && queueStatus.total_queued === 0)}
                >
                  <Ban className="h-4 w-4" />
                  모든 Run 취소
                </Button>
              )}
            </div>
          </div>
        ) : (
          <p className="text-[13px] text-muted-foreground">{queueError ?? '큐 상태를 조회할 수 없습니다.'}</p>
        )}
      </section>

      <ConfirmDialog
        open={confirm === 'reset'}
        onOpenChange={(v) => !v && setConfirm(null)}
        title="실행 중 표시 초기화"
        description="실행 중으로 등록된 Run 표시를 지웁니다. 정말 실행 중인 Run 이 있으면 상태가 엇갈릴 수 있습니다."
        confirmLabel="초기화"
        destructive
        busy={resetting}
        onConfirm={handleResetActive}
      />
      <ConfirmDialog
        open={confirm === 'cancel'}
        onOpenChange={(v) => !v && setConfirm(null)}
        title="모든 Run 취소"
        description="실행 중 · 대기 중인 모든 Run 을 취소합니다. 진행 중인 Plan · Apply 가 멈추고 대기열이 비워집니다."
        confirmLabel="모두 취소"
        destructive
        busy={cancelling}
        onConfirm={handleCancelAll}
      />
    </div>
  )
}
