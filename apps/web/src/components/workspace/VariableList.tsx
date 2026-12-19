import { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { Plus, Trash2, AlertCircle } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { useToast } from '@/hooks/use-toast'
import { useVariables } from '@/hooks/useVariables'
import { useWorkspacePermissions } from '@/hooks/useWorkspacePermissions'
import { projectApi } from '@/services/project-api'
import { VariableAddForm } from './VariableAddForm'
import { VariableKindChips, VariableValueCell } from './VariableCells'
import type { Variable, VariableCreate } from '@/types'

interface VariableListProps {
  workspaceId: string
  /** 상속된 프로젝트 변수를 함께 보여 준다 */
  projectId?: string
}

const sameSlot = (a: Variable, b: Variable) => a.key === b.key && a.category === b.category

/** 워크스페이스 변수: 병합 순서 · 변수 추가 · 이 워크스페이스 · 상속된 값 */
export function VariableList({ workspaceId, projectId }: VariableListProps) {
  const { canManageVariables: canEdit } = useWorkspacePermissions(workspaceId)
  const { toast } = useToast()

  const {
    variables, loading, error, deleting: hookDeleting,
    createVariable, deleteVariable,
  } = useVariables(workspaceId)

  const [formOpen, setFormOpen] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<Variable | null>(null)
  const [inherited, setInherited] = useState<Variable[] | null>(null)

  // 프로젝트 변수 (읽기 전용). 볼 권한이 없으면 표를 숨긴다.
  useEffect(() => {
    if (!projectId) return
    let cancelled = false
    projectApi
      .listVariables(projectId)
      .then(({ data }) => {
        if (cancelled) return
        const list = Array.isArray(data) ? data : (data as { items?: Variable[] })?.items ?? []
        setInherited(list)
      })
      .catch(() => { if (!cancelled) setInherited(null) })
    return () => { cancelled = true }
  }, [projectId])

  const overrides = useMemo(
    () => new Set((inherited ?? []).filter((p) => variables.some((w) => sameSlot(w, p))).map((p) => `${p.category}:${p.key}`)),
    [inherited, variables],
  )

  async function handleCreate(data: VariableCreate) {
    await createVariable(data)
    toast({ title: '변수가 생성되었습니다.' })
    setFormOpen(false)
  }

  async function handleDelete() {
    if (!deleteTarget) return
    try {
      await deleteVariable(deleteTarget.id)
      toast({ title: '변수가 삭제되었습니다.' })
    } catch {
      // error is set by the hook
    } finally {
      setDeleteTarget(null)
    }
  }

  if (loading) {
    return (
      <div className="space-y-3">
        <Skeleton className="h-12 w-full" />
        {Array.from({ length: 3 }).map((_, i) => (
          <Skeleton key={i} className="h-11 w-full" />
        ))}
      </div>
    )
  }

  if (error) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-12 text-sm text-destructive">
        <AlertCircle className="h-5 w-5" />
        <span>{error}</span>
      </div>
    )
  }

  const th = 'px-3 py-2.5 font-medium first:pl-5 last:pr-5'
  const td = 'px-3 py-3 align-top first:pl-5 last:pr-5'

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2 text-[13px]">
          <span className="text-muted-foreground">실행 시 병합 순서</span>
          {inherited && (
            <>
              <span className="rounded-full border bg-card px-2.5 py-0.5">프로젝트 · {inherited.length}</span>
              <span aria-hidden="true" className="text-muted-foreground">→</span>
            </>
          )}
          <span className="rounded-full bg-foreground px-2.5 py-0.5 text-background">워크스페이스 · {variables.length}</span>
          <span className="text-xs text-muted-foreground">같은 키 · 종류면 오른쪽 값이 이깁니다</span>
        </div>
        {canEdit && !formOpen && (
          <Button onClick={() => setFormOpen(true)}>
            <Plus className="h-4 w-4" strokeWidth={2} />
            변수 추가
          </Button>
        )}
      </div>

      {canEdit && formOpen && <VariableAddForm onSubmit={handleCreate} onCancel={() => setFormOpen(false)} />}

      <section aria-labelledby="ws-vars" className="overflow-hidden rounded-card border bg-card">
        <div className="flex flex-wrap items-center justify-between gap-2 px-5 py-4">
          <h2 id="ws-vars" className="text-base font-semibold">
            이 워크스페이스 <span className="font-medium text-muted-foreground">{variables.length}</span>
          </h2>
          <span className="text-xs text-muted-foreground">값 변경은 다음 Run 부터 적용됩니다</span>
        </div>
        {variables.length === 0 ? (
          <p className="border-t border-line-soft px-5 py-8 text-center text-sm text-muted-foreground dark:border-border">
            등록된 변수가 없습니다.
          </p>
        ) : (
          <div className="relative overflow-x-auto">
            <table className="w-full min-w-[640px] border-collapse text-[13px]">
              <thead>
                <tr className="bg-muted text-left text-xs text-muted-foreground">
                  <th scope="col" className={th}>키</th>
                  <th scope="col" className={th}>값</th>
                  <th scope="col" className={th}>종류</th>
                  <th scope="col" className={th}>비고</th>
                  {canEdit && <th scope="col" className={th}><span className="sr-only">작업</span></th>}
                </tr>
              </thead>
              <tbody>
                {variables.map((v) => (
                  <tr key={v.id} className="border-t border-line-soft hover:bg-muted/60 dark:border-border">
                    <td className={`${td} font-mono font-medium`}>{v.key}</td>
                    <td className={td}><VariableValueCell v={v} /></td>
                    <td className={td}><VariableKindChips v={v} /></td>
                    <td className={`${td} text-muted-foreground`}>
                      {overrides.has(`${v.category}:${v.key}`) ? '프로젝트 값을 덮어씀' : '—'}
                    </td>
                    {canEdit && (
                      <td className={`${td} text-right`}>
                        <Button
                          size="icon"
                          variant="ghost"
                          className="h-8 w-8 text-danger hover:bg-danger-bg hover:text-danger"
                          onClick={() => setDeleteTarget(v)}
                          aria-label={`${v.key} 삭제`}
                        >
                          <Trash2 className="h-4 w-4" />
                        </Button>
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {inherited && inherited.length > 0 && (
        <section aria-labelledby="ws-vars-inherited" className="overflow-hidden rounded-card border bg-card">
          <div className="flex flex-wrap items-center justify-between gap-2 px-5 py-4">
            <h2 id="ws-vars-inherited" className="text-base font-semibold">
              상속된 값 <span className="font-medium text-muted-foreground">{inherited.length}</span>
            </h2>
            <span className="text-xs text-muted-foreground">읽기 전용 · 원래 위치에서 편집하세요</span>
          </div>
          <div className="relative overflow-x-auto">
            <table className="w-full min-w-[640px] border-collapse text-[13px]">
              <thead>
                <tr className="bg-muted text-left text-xs text-muted-foreground">
                  <th scope="col" className={th}>키</th>
                  <th scope="col" className={th}>값</th>
                  <th scope="col" className={th}>출처</th>
                  <th scope="col" className={th}>상태</th>
                </tr>
              </thead>
              <tbody>
                {inherited.map((v) => {
                  const shadowed = overrides.has(`${v.category}:${v.key}`)
                  return (
                    <tr key={v.id} className="border-t border-line-soft dark:border-border">
                      <td className={`${td} font-mono`}>{v.key}</td>
                      <td className={td}><VariableValueCell v={v} /></td>
                      <td className={td}>
                        <Link to={`/projects/${projectId}?tab=variables`} className="text-[#1E47C2] hover:text-foreground dark:text-info">
                          프로젝트 변수
                        </Link>
                      </td>
                      <td className={`${td} ${shadowed ? 'text-warning' : 'text-muted-foreground'}`}>
                        {shadowed ? '워크스페이스 값에 가려짐' : '적용됨'}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {/* 삭제 확인 다이얼로그 */}
      <Dialog open={!!deleteTarget} onOpenChange={v => !v && setDeleteTarget(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>변수 삭제</DialogTitle>
            <DialogDescription>
              <strong>{deleteTarget?.key}</strong> 변수를 삭제하시겠습니까? 이 작업은 되돌릴 수 없습니다.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteTarget(null)} disabled={hookDeleting}>
              취소
            </Button>
            <Button variant="destructive" onClick={handleDelete} disabled={hookDeleting}>
              {hookDeleting ? '삭제 중...' : '삭제'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
