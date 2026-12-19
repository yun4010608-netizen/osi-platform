import { useState } from 'react'
import { Plus, Pencil, Trash2, AlertCircle } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { ConfirmDialog } from '@/components/osi/ConfirmDialog'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useToast } from '@/hooks/use-toast'
import { useProjectVariables } from '@/hooks/useProjectVariables'
import { VariableForm } from '@/components/workspace/VariableForm'
import { VariableAddForm } from '@/components/workspace/VariableAddForm'
import { VariableKindChips, VariableValueCell } from '@/components/workspace/VariableCells'
import type { Variable, VariableCreate } from '@/types'

interface ProjectVariablesTabProps {
  projectId: string
}

/** 프로젝트 변수: 이 프로젝트의 모든 워크스페이스가 물려받는다 (같은 키 · 종류면 워크스페이스 값이 이긴다) */
export function ProjectVariablesTab({ projectId }: ProjectVariablesTabProps) {
  const { hasPermission } = useOsiAuth()
  const canEdit = hasPermission('project:manage_variables')
  const { toast } = useToast()

  const {
    variables, loading, error, deleting: hookDeleting,
    createVariable, updateVariable, deleteVariable,
  } = useProjectVariables(projectId)

  const [adding, setAdding] = useState(false)
  const [editTarget, setEditTarget] = useState<Variable | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Variable | null>(null)

  async function handleCreate(data: VariableCreate) {
    await createVariable(data)
    toast({ title: '변수가 생성되었습니다.' })
    setAdding(false)
  }

  // 수정: 서버는 HCL 을 variable_type 으로 받는다 (hcl 필드는 쓰지 않는다)
  async function handleUpdate(data: { key: string; value: string; category: 'terraform' | 'env'; sensitive: boolean; hcl: boolean }) {
    if (!editTarget) return
    const wasHcl = editTarget.variable_type === 'hcl'
    const variableType = data.hcl ? 'hcl' : wasHcl ? 'string' : editTarget.variable_type
    await updateVariable(editTarget.id, {
      key: data.key,
      value: data.value,
      category: data.category,
      sensitive: data.sensitive,
      ...(variableType ? { variable_type: variableType } : {}),
    })
    toast({ title: '변수가 수정되었습니다.' })
    setEditTarget(null)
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
      {canEdit && adding && <VariableAddForm onSubmit={handleCreate} onCancel={() => setAdding(false)} />}

      <section aria-labelledby="prj-vars-h" className="overflow-hidden rounded-card border bg-card">
        <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
          <div className="flex flex-col gap-0.5">
            <h2 id="prj-vars-h" className="text-base font-semibold">{`프로젝트 변수 ${variables.length}`}</h2>
            <span className="text-xs text-muted-foreground">
              모든 워크스페이스가 물려받습니다. 같은 키 · 종류의 워크스페이스 변수가 있으면 그 값이 이깁니다.
            </span>
          </div>
          {canEdit && !adding && (
            <Button size="sm" onClick={() => setAdding(true)}>
              <Plus className="h-4 w-4" strokeWidth={2} />
              변수 추가
            </Button>
          )}
        </div>
        {variables.length === 0 ? (
          <p className="border-t border-line-soft px-5 py-8 text-center text-sm text-muted-foreground dark:border-border">
            등록된 변수가 없습니다.
          </p>
        ) : (
          <div className="relative overflow-x-auto">
            <table className="w-full min-w-[600px] border-collapse text-[13px]">
              <thead>
                <tr className="bg-muted text-left text-xs text-muted-foreground">
                  <th scope="col" className={th}>키</th>
                  <th scope="col" className={th}>값</th>
                  <th scope="col" className={th}>종류</th>
                  {canEdit && <th scope="col" className={th}><span className="sr-only">작업</span></th>}
                </tr>
              </thead>
              <tbody>
                {variables.map((v) => (
                  <tr key={v.id} className="border-t border-line-soft hover:bg-muted/60 dark:border-border">
                    <td className={`${td} font-mono font-medium`}>{v.key}</td>
                    <td className={td}><VariableValueCell v={v} /></td>
                    <td className={td}><VariableKindChips v={v} /></td>
                    {canEdit && (
                      <td className={`${td} text-right`}>
                        <span className="inline-flex gap-1">
                          <Button
                            size="icon"
                            variant="ghost"
                            className="h-8 w-8"
                            aria-label={`${v.key} 편집`}
                            onClick={() => setEditTarget({ ...v, hcl: v.variable_type === 'hcl' || v.hcl })}
                          >
                            <Pencil className="h-4 w-4" />
                          </Button>
                          <Button
                            size="icon"
                            variant="ghost"
                            className="h-8 w-8 text-danger hover:bg-danger-bg hover:text-danger"
                            aria-label={`${v.key} 삭제`}
                            onClick={() => setDeleteTarget(v)}
                          >
                            <Trash2 className="h-4 w-4" />
                          </Button>
                        </span>
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <VariableForm
        open={!!editTarget}
        onClose={() => setEditTarget(null)}
        workspaceId={projectId}
        variable={editTarget ?? undefined}
        onSave={handleUpdate}
      />

      <ConfirmDialog
        open={!!deleteTarget}
        onOpenChange={(v) => !v && setDeleteTarget(null)}
        title="변수 삭제"
        description={<><strong>{deleteTarget?.key}</strong> 변수를 삭제하시겠습니까? 이 작업은 되돌릴 수 없습니다.</>}
        confirmLabel="삭제"
        destructive
        busy={hookDeleting}
        onConfirm={handleDelete}
      />
    </div>
  )
}
