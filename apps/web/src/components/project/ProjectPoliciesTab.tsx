import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { cn } from '@/lib/utils'
import { projectApi } from '@/services/project-api'
import { adminApi } from '@/services/admin-api'
import type { Policy } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface ProjectPoliciesTabProps {
  projectId: string
}

function EnforcementChip({ level }: { level: Policy['enforcement_level'] }) {
  const mandatory = level === 'mandatory'
  return (
    <span
      className={cn(
        'rounded border px-1.5 text-xs font-medium',
        mandatory ? 'border-policy/40 text-policy' : 'border-warning/40 text-warning',
      )}
    >
      {mandatory ? '필수' : '권고'}
    </span>
  )
}

/**
 * 프로젝트 정책: 이 프로젝트에 붙인 정책 · 조직 전체에 자동으로 걸리는 정책.
 * 붙이기 · 떼기는 operator 이상이고, 서버가 프로젝트 admin 레벨을 다시 확인한다.
 */
export function ProjectPoliciesTab({ projectId }: ProjectPoliciesTabProps) {
  const { userRole } = useOsiAuth()
  const canManage = userRole === 'administrator' || userRole === 'operator'

  const [attached, setAttached] = useState<Policy[]>([])
  const [orgWide, setOrgWide] = useState<Policy[]>([])
  const [catalog, setCatalog] = useState<Policy[]>([])
  const [loading, setLoading] = useState(true)
  const [removing, setRemoving] = useState<string | null>(null)
  const [attaching, setAttaching] = useState(false)
  const [policyId, setPolicyId] = useState('')
  const [error, setError] = useState<string | null>(null)

  const fetchAll = useCallback(async () => {
    setLoading(true)
    try {
      const [attachedRes, effectiveRes] = await Promise.all([
        projectApi.listPolicies(projectId),
        projectApi.listEffectivePolicies(projectId),
      ])
      setAttached(Array.isArray(attachedRes.data.items) ? attachedRes.data.items : [])
      // 조직 전체(자동 적용) = 실제 적용 정책 중 scope=organization
      const effective = Array.isArray(effectiveRes.data.policies) ? effectiveRes.data.policies : []
      setOrgWide(effective.filter((p) => p.scope === 'organization'))
    } catch {
      setAttached([])
      setOrgWide([])
    } finally {
      setLoading(false)
    }
  }, [projectId])

  useEffect(() => { fetchAll() }, [fetchAll])

  // 붙일 수 있는 정책 목록 (operator 이상만 조회할 수 있다)
  useEffect(() => {
    if (!canManage) return
    let cancelled = false
    adminApi.getPolicies()
      .then(({ data }) => {
        if (cancelled) return
        const list = Array.isArray(data) ? data : (data as { items?: Policy[] })?.items ?? []
        setCatalog(list)
      })
      .catch(() => { if (!cancelled) setCatalog([]) })
    return () => { cancelled = true }
  }, [canManage])

  const selectable = catalog.filter((p) => p.scope === 'project' && !attached.some((a) => a.id === p.id))

  async function handleAttach(e: FormEvent) {
    e.preventDefault()
    if (!policyId) return
    setAttaching(true)
    setError(null)
    try {
      await projectApi.attachPolicy(projectId, policyId)
      setPolicyId('')
      await fetchAll()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '정책 부착에 실패했습니다.'))
    } finally {
      setAttaching(false)
    }
  }

  async function handleDetach(id: string) {
    setRemoving(id)
    setError(null)
    try {
      await projectApi.detachPolicy(projectId, id)
      await fetchAll()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '정책 해제에 실패했습니다.'))
    } finally {
      setRemoving(null)
    }
  }

  if (loading) {
    return (
      <div className="space-y-3">
        {Array.from({ length: 3 }).map((_, i) => (
          <Skeleton key={i} className="h-12 w-full" />
        ))}
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-5">
      <section aria-labelledby="prj-pol-h" className="overflow-hidden rounded-card border bg-card">
        <div className="flex flex-col gap-0.5 px-5 py-4">
          <h2 id="prj-pol-h" className="text-base font-semibold">{`이 프로젝트에 붙인 정책 ${attached.length}`}</h2>
          <span className="text-xs text-muted-foreground">이 프로젝트의 모든 워크스페이스 Plan 에 적용됩니다</span>
        </div>
        {attached.length === 0 ? (
          <p className="border-t border-line-soft px-5 py-8 text-center text-sm text-muted-foreground dark:border-border">
            부착된 정책이 없습니다.
          </p>
        ) : (
          <ul>
            {attached.map((p) => (
              <li key={p.id} className="flex flex-wrap items-center justify-between gap-3 border-t border-line-soft px-5 py-3 dark:border-border">
                <span className="flex min-w-0 flex-col gap-0.5">
                  <span className="flex items-center gap-2">
                    <span className="truncate font-mono text-[13px] font-semibold">{p.name}</span>
                    <EnforcementChip level={p.enforcement_level} />
                    {!p.enabled && <span className="rounded bg-neutral-bg px-1.5 text-xs text-neutral">비활성</span>}
                  </span>
                  {p.description && <span className="truncate text-xs text-muted-foreground">{p.description}</span>}
                </span>
                {canManage && (
                  <Button
                    size="icon"
                    variant="ghost"
                    className="h-8 w-8 text-danger hover:bg-danger-bg hover:text-danger"
                    onClick={() => handleDetach(p.id)}
                    disabled={removing === p.id}
                    aria-label={`${p.name} 떼기`}
                  >
                    <Trash2 className="h-4 w-4" />
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
        {canManage && (
          <form onSubmit={handleAttach} className="flex flex-wrap items-end gap-3 border-t border-line-soft bg-muted/50 px-5 py-4 dark:border-border">
            <div className="flex min-w-[240px] flex-col gap-1.5">
              <label htmlFor="prj-pol-add" className="text-[13px] font-medium">정책 붙이기</label>
              <select
                id="prj-pol-add"
                value={policyId}
                onChange={(e) => setPolicyId(e.target.value)}
                className="h-10 rounded-lg border border-input bg-card px-3 text-sm"
              >
                <option value="">정책 선택</option>
                {selectable.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} ({p.enforcement_level === 'mandatory' ? '필수' : '권고'})
                  </option>
                ))}
              </select>
            </div>
            <Button type="submit" disabled={attaching || !policyId}>
              {attaching ? '붙이는 중...' : '붙이기'}
            </Button>
            {selectable.length === 0 && (
              <p className="basis-full text-xs text-muted-foreground">붙일 수 있는 프로젝트 정책이 없습니다. 정책 화면에서 범위를 "선택한 프로젝트" 로 만드세요.</p>
            )}
          </form>
        )}
        {error && <p role="alert" className="border-t border-line-soft px-5 py-3 text-sm text-danger dark:border-border">{error}</p>}
      </section>

      {orgWide.length > 0 && (
        <section aria-labelledby="prj-pol-org-h" className="overflow-hidden rounded-card border bg-card">
          <div className="flex flex-col gap-0.5 px-5 py-4">
            <h2 id="prj-pol-org-h" className="text-base font-semibold">{`조직 전체 정책 ${orgWide.length}`}</h2>
            <span className="text-xs text-muted-foreground">모든 프로젝트에 자동으로 적용됩니다 (여기서는 뗄 수 없습니다)</span>
          </div>
          <ul>
            {orgWide.map((p) => (
              <li key={p.id} className="flex items-center gap-2 border-t border-line-soft px-5 py-3 dark:border-border">
                <span className="font-mono text-[13px]">{p.name}</span>
                <EnforcementChip level={p.enforcement_level} />
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}
