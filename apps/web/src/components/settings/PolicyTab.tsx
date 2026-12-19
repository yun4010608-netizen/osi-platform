import { useState } from 'react'
import { Plus, AlertCircle, ShieldCheck } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { usePolicies } from '@/hooks/usePolicies'
import { PolicyForm } from './PolicyForm'
import { cn } from '@/lib/utils'
import { REGO_TEMPLATES } from './regoTemplates'

type ViewState =
  | { mode: 'list' }
  | { mode: 'create' }
  | { mode: 'edit'; policyId: string }

/** 정책 관리 탭 (admin) — plan-policy-enforcement */
export function PolicyTab() {
  const { policies, loading, error, refetch } = usePolicies()
  const [view, setView] = useState<ViewState>({ mode: 'list' })

  // 폼(별도 usePolicies 인스턴스)에서 생성/수정 후 목록으로 돌아올 때 갱신한다.
  const handleBack = () => {
    setView({ mode: 'list' })
    refetch()
  }

  if (view.mode === 'create') return <PolicyForm onBack={handleBack} />
  if (view.mode === 'edit') return <PolicyForm policyId={view.policyId} onBack={handleBack} />

  if (loading) {
    return (
      <div className="space-y-3 pt-4">
        {Array.from({ length: 3 }).map((_, i) => (
          <Skeleton key={i} className="h-16 w-full" />
        ))}
      </div>
    )
  }

  if (error) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-12 text-muted-foreground">
        <AlertCircle className="h-8 w-8" />
        <p className="text-sm">{error}</p>
      </div>
    )
  }

  return (
    <section aria-labelledby="policies-h" className="overflow-hidden rounded-card border bg-card">
      <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
        <div className="flex flex-col gap-0.5">
          <h2 id="policies-h" className="text-base font-semibold">
            등록된 정책 <span className="font-medium text-muted-foreground">{policies.length}</span>
          </h2>
          <span className="text-xs text-muted-foreground">
            Plan 이 끝나고 Apply 전에 OPA 로 평가합니다. 조직 전체 또는 프로젝트 단위로 적용됩니다.
          </span>
        </div>
        <Button size="sm" onClick={() => setView({ mode: 'create' })}>
          <Plus className="h-4 w-4" strokeWidth={2} />
          정책 생성
        </Button>
      </div>

      {policies.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-2 border-t border-line-soft py-16 text-muted-foreground dark:border-border">
          <ShieldCheck className="h-8 w-8" />
          <p className="text-sm font-medium text-foreground">등록된 정책이 없습니다.</p>
          <p className="max-w-md text-center text-[13px]">
            정책이 없으면 Plan 은 검사 없이 승인 단계로 갑니다. 예시 정책 {REGO_TEMPLATES.length}개(필수 태그, 공개 접근 차단 등)
            중에서 골라 시작할 수 있습니다.
          </p>
          <Button size="sm" variant="outline" className="mt-2" onClick={() => setView({ mode: 'create' })}>
            예시 정책으로 시작
          </Button>
        </div>
      ) : (
        <ul>
          {policies.map((p) => {
            const mandatory = p.enforcement_level === 'mandatory'
            return (
              <li key={p.id} className="border-t border-line-soft dark:border-border">
                <button
                  type="button"
                  onClick={() => setView({ mode: 'edit', policyId: p.id })}
                  className="flex w-full flex-wrap items-center justify-between gap-3 px-5 py-3.5 text-left hover:bg-muted/60"
                >
                  <span className="flex min-w-0 flex-col gap-0.5">
                    <span className="flex items-center gap-2">
                      <span className="truncate font-mono text-[13px] font-semibold">{p.name}</span>
                      {!p.enabled && (
                        <span className="rounded bg-neutral-bg px-1.5 text-xs font-medium text-neutral">비활성</span>
                      )}
                    </span>
                    {p.description && <span className="truncate text-xs text-muted-foreground">{p.description}</span>}
                  </span>
                  <span className="flex shrink-0 items-center gap-2">
                    <span
                      className={cn(
                        'rounded border px-1.5 text-xs font-medium',
                        mandatory ? 'border-policy/40 text-policy' : 'border-warning/40 text-warning',
                      )}
                    >
                      {mandatory ? '필수 — 위반 시 차단' : '권고 — 경고만'}
                    </span>
                    <span className="rounded bg-secondary px-1.5 text-xs text-ink-2 dark:text-muted-foreground">
                      {p.scope === 'organization' ? '조직 전체' : '프로젝트'}
                    </span>
                  </span>
                </button>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
