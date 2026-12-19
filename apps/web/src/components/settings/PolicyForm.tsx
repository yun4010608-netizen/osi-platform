import { useState, useEffect, type FormEvent } from 'react'
import { ArrowLeft, Loader2, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { useToast } from '@/hooks/use-toast'
import { usePolicies } from '@/hooks/usePolicies'
import { adminApi } from '@/services/admin-api'
import { projectApi } from '@/services/project-api'
import { RegoEditor } from './RegoEditor'
import { REGO_TEMPLATES } from './regoTemplates'
import { ConfirmDialog } from '@/components/osi/ConfirmDialog'
import { cn } from '@/lib/utils'
import type {
  PolicyCreateRequest,
  PolicyUpdateRequest,
  PolicyEnforcementLevel,
  PolicyScope,
  Project,
} from '@/types'

const DEFAULT_REGO = `package osi.policy

import rego.v1

# input 은 \`tofu show -json\` 결과입니다.
# 위반이 있으면 deny 집합에 문자열 메시지를 추가하세요.
# 위 "템플릿에서 시작"에서 자주 쓰는 규칙을 골라 넣을 수 있습니다.
#
# 예) Owner 태그 누락 검사:
# deny contains msg if {
#   rc := input.resource_changes[_]
#   rc.change.actions[_] != "delete"
#   not rc.change.after.tags.Owner
#   msg := sprintf("%s: Owner 태그가 필요합니다", [rc.address])
# }
`

interface PolicyFormProps {
  /** 정책 ID (수정 모드). 없으면 생성 모드 */
  policyId?: string
  onBack: () => void
}

interface FieldErrors {
  [field: string]: string
}

export function PolicyForm({ policyId, onBack }: PolicyFormProps) {
  const isEdit = Boolean(policyId)
  const { createPolicy, updatePolicy, deletePolicy, getPolicy, saving, deleting } = usePolicies()
  const { toast } = useToast()

  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false)
  const [loadingPolicy, setLoadingPolicy] = useState(false)

  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [rego, setRego] = useState(DEFAULT_REGO)
  const [enforcementLevel, setEnforcementLevel] = useState<PolicyEnforcementLevel>('mandatory')
  const [scope, setScope] = useState<PolicyScope>('project')
  const [enabled, setEnabled] = useState(true)
  const [templateId, setTemplateId] = useState('')

  const [projects, setProjects] = useState<Project[]>([])
  const [selectedProjectIds, setSelectedProjectIds] = useState<string[]>([])

  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({})

  // 프로젝트 목록 로드 (프로젝트 선택 UI용)
  useEffect(() => {
    let cancelled = false
    projectApi
      .list()
      .then(({ data }) => {
        if (!cancelled) setProjects(Array.isArray(data.items) ? data.items : [])
      })
      .catch(() => { if (!cancelled) setProjects([]) })
    return () => { cancelled = true }
  }, [])

  // 수정 모드: 정책 본문 + 부착된 프로젝트 로드
  useEffect(() => {
    if (!policyId) return
    let cancelled = false
    setLoadingPolicy(true)
    getPolicy(policyId)
      .then((p) => {
        if (cancelled) return
        setName(p.name)
        setDescription(p.description ?? '')
        setRego(p.rego)
        setEnforcementLevel(p.enforcement_level)
        setScope(p.scope)
        setEnabled(p.enabled)
      })
      .catch(() => {
        if (!cancelled) toast({ variant: 'destructive', title: '정책을 불러올 수 없습니다.' })
      })
      .finally(() => { if (!cancelled) setLoadingPolicy(false) })

    adminApi
      .getPolicyProjects(policyId)
      .then(({ data }) => {
        if (!cancelled) setSelectedProjectIds((data.items ?? []).map((i) => i.project_id))
      })
      .catch(() => { /* 부착 조회 실패는 무시 (빈 선택) */ })

    return () => { cancelled = true }
  }, [policyId, getPolicy, toast])

  const applyTemplate = (id: string) => {
    setTemplateId(id)
    const tpl = REGO_TEMPLATES.find((t) => t.id === id)
    if (!tpl) return
    setRego(tpl.rego)
    setEnforcementLevel(tpl.enforcement_level)
    if (!name.trim()) setName(tpl.name)
    if (!description.trim()) setDescription(tpl.description)
    if (fieldErrors.rego) setFieldErrors((p) => { const n = { ...p }; delete n.rego; return n })
  }

  const toggleProject = (id: string) => {
    setSelectedProjectIds((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    )
  }

  const validate = (): boolean => {
    const errors: FieldErrors = {}
    if (!name.trim()) errors.name = '이름은 필수입니다.'
    if (!rego.trim()) errors.rego = 'Rego 정책 코드는 필수입니다.'
    setFieldErrors(errors)
    return Object.keys(errors).length === 0
  }

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setFieldErrors({})
    if (!validate()) return

    try {
      let savedId = policyId
      if (isEdit && policyId) {
        const payload: PolicyUpdateRequest = {
          name: name.trim(),
          description: description.trim(),
          rego,
          enforcement_level: enforcementLevel,
          scope,
          enabled,
        }
        await updatePolicy(policyId, payload)
      } else {
        const payload: PolicyCreateRequest = {
          name: name.trim(),
          description: description.trim(),
          rego,
          enforcement_level: enforcementLevel,
          scope,
          enabled,
        }
        const created = await createPolicy(payload)
        savedId = created.id
      }

      // 프로젝트 범위면 부착 집합을 동기화 (조직 전역은 자동 적용이라 스킵)
      if (scope === 'project' && savedId) {
        try {
          await adminApi.setPolicyProjects(savedId, selectedProjectIds)
        } catch {
          toast({
            variant: 'destructive',
            title: '프로젝트 연결 저장 실패',
            description: '정책은 저장되었으나 프로젝트 부착에 실패했습니다. 프로젝트의 "정책" 탭에서 다시 시도하세요.',
          })
        }
      }

      toast({ title: isEdit ? '정책이 수정되었습니다.' : '정책이 생성되었습니다.' })
      onBack()
    } catch (err: unknown) {
      const axiosErr = err as { response?: { status?: number; data?: { detail?: string | Array<{ loc?: string[]; msg?: string }> } } }
      const status = axiosErr?.response?.status
      const data = axiosErr?.response?.data

      if (status === 400) {
        // 엔진 Rego 검증 실패
        setFieldErrors({ rego: typeof data?.detail === 'string' ? data.detail : 'Rego 정책이 유효하지 않습니다.' })
      } else if (status === 409) {
        setFieldErrors({ name: '이미 사용 중인 이름입니다.' })
      } else if (status === 422 && Array.isArray(data?.detail)) {
        const errors: FieldErrors = {}
        for (const item of data.detail) {
          const field = item.loc?.[item.loc.length - 1]
          if (field) errors[field] = item.msg ?? ''
        }
        setFieldErrors(errors)
      } else {
        toast({
          variant: 'destructive',
          title: isEdit ? '수정 실패' : '생성 실패',
          description: (typeof data?.detail === 'string' ? data.detail : null) || '요청을 처리할 수 없습니다.',
        })
      }
    }
  }

  const handleDelete = async () => {
    if (!policyId) return
    try {
      await deletePolicy(policyId)
      toast({ title: '정책이 삭제되었습니다.' })
      onBack()
    } catch {
      toast({ variant: 'destructive', title: '정책 삭제에 실패했습니다.' })
    } finally {
      setDeleteDialogOpen(false)
    }
  }

  if (loadingPolicy) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
      </div>
    )
  }

  const segment = (active: boolean) =>
    cn(
      'h-8 rounded-[7px] px-3.5 text-[13px]',
      active ? 'bg-card font-semibold shadow-sm' : 'text-muted-foreground hover:text-foreground',
    )

  return (
    <div className="flex flex-col gap-4">
      <Button variant="ghost" size="sm" onClick={onBack} className="-ml-2 self-start text-muted-foreground">
        <ArrowLeft className="h-4 w-4" />
        정책 목록
      </Button>

      <form onSubmit={handleSubmit} aria-labelledby="policy-form-h" className="flex flex-col gap-5 rounded-card border bg-card p-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 id="policy-form-h" className="font-mono text-base font-semibold">
            {isEdit ? name || '정책' : '새 정책'}
          </h2>
          <div className="flex gap-2">
            <Button type="button" variant="outline" onClick={onBack} disabled={saving}>변경 취소</Button>
            <Button type="submit" disabled={saving}>
              {saving && <Loader2 className="h-4 w-4 animate-spin" />}
              {isEdit ? '저장' : '만들기'}
            </Button>
          </div>
        </div>

        <div className="grid gap-4 md:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="policy-name">이름 *</Label>
            <Input
              id="policy-name"
              value={name}
              onChange={(e) => {
                setName(e.target.value)
                if (fieldErrors.name) setFieldErrors((p) => { const n = { ...p }; delete n.name; return n })
              }}
              placeholder="require-owner-tag"
              className="font-mono"
              aria-invalid={!!fieldErrors.name}
            />
            {fieldErrors.name && <p className="text-sm text-danger">{fieldErrors.name}</p>}
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="policy-desc">설명</Label>
            <Input
              id="policy-desc"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="정책의 목적을 간단히 설명하세요."
            />
          </div>
        </div>

        <div className="flex flex-wrap gap-x-8 gap-y-4">
          <div className="flex flex-col gap-1.5">
            <span id="policy-enf" className="text-sm font-medium">적용 수준</span>
            <div role="radiogroup" aria-labelledby="policy-enf" className="inline-flex w-fit gap-0.5 rounded-[9px] bg-secondary p-[3px]">
              {([['mandatory', '필수 — 위반 시 차단'], ['advisory', '권고 — 경고만']] as const).map(([value, label]) => (
                <button
                  key={value}
                  type="button"
                  role="radio"
                  aria-checked={enforcementLevel === value}
                  onClick={() => setEnforcementLevel(value)}
                  className={segment(enforcementLevel === value)}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>
          <div className="flex flex-col gap-1.5">
            <span id="policy-scope" className="text-sm font-medium">적용 범위</span>
            <div role="radiogroup" aria-labelledby="policy-scope" className="inline-flex w-fit gap-0.5 rounded-[9px] bg-secondary p-[3px]">
              {([['organization', '조직 전체'], ['project', '선택한 프로젝트']] as const).map(([value, label]) => (
                <button
                  key={value}
                  type="button"
                  role="radio"
                  aria-checked={scope === value}
                  onClick={() => setScope(value)}
                  className={segment(scope === value)}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>
          <div className="flex items-center gap-3 self-end">
            <Switch id="policy-enabled" checked={enabled} onCheckedChange={setEnabled} />
            <label htmlFor="policy-enabled" className="flex flex-col text-sm">
              <span className="font-medium">활성화</span>
              <span className="text-xs text-muted-foreground">끄면 Plan 평가에서 빠집니다</span>
            </label>
          </div>
        </div>

        {/* 프로젝트 선택 (scope=project 일 때만) */}
        {scope === 'project' && (
          <fieldset className="flex flex-col gap-2">
            <legend className="text-sm font-medium">적용할 프로젝트</legend>
            <p className="text-xs text-muted-foreground">
              고른 프로젝트의 모든 워크스페이스 Plan 에 이 정책을 적용합니다. 프로젝트의 "정책" 탭에서도 바꿀 수 있습니다.
            </p>
            {projects.length === 0 ? (
              <p className="text-sm text-muted-foreground">프로젝트가 없습니다.</p>
            ) : (
              <div className="flex flex-wrap gap-1.5">
                {projects.map((pr) => {
                  const checked = selectedProjectIds.includes(pr.id)
                  return (
                    <label
                      key={pr.id}
                      className={cn(
                        'inline-flex h-8 cursor-pointer items-center gap-2 rounded-full border px-3 text-[13px]',
                        checked ? 'border-foreground bg-foreground text-background' : 'border-input bg-card hover:bg-muted',
                      )}
                    >
                      <input type="checkbox" className="sr-only" checked={checked} onChange={() => toggleProject(pr.id)} />
                      {pr.name}
                    </label>
                  )
                })}
              </div>
            )}
            {selectedProjectIds.length > 0 && (
              <p className="text-xs text-muted-foreground">{selectedProjectIds.length}개 프로젝트 선택됨</p>
            )}
          </fieldset>
        )}

        {/* Rego */}
        <div className="flex flex-col gap-2">
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-t-inner border border-b-0 bg-muted px-3 py-2">
            <span className="font-mono text-[13px] font-semibold">policy.rego</span>
            <label className="flex items-center gap-2 text-xs text-muted-foreground">
              템플릿
              <select
                value={templateId}
                onChange={(e) => applyTemplate(e.target.value)}
                className="h-8 rounded-lg border border-input bg-card px-2 text-xs text-foreground"
              >
                <option value="">템플릿에서 시작 (선택)</option>
                {REGO_TEMPLATES.map((t) => (
                  <option key={t.id} value={t.id}>{t.name}</option>
                ))}
              </select>
            </label>
          </div>
          <div className="-mt-2">
            <RegoEditor value={rego} onChange={setRego} />
          </div>
          <p className="text-xs text-muted-foreground">
            패키지는 <code className="font-mono">package osi.policy</code>, 위반은{' '}
            <code className="font-mono">deny</code> 집합으로 작성합니다. 저장할 때 엔진이 문법을 검증합니다.
          </p>
          {fieldErrors.rego && <p role="alert" className="text-sm text-danger">{fieldErrors.rego}</p>}
        </div>
      </form>

      {/* Delete — edit mode only */}
      {isEdit && policyId && (
        <>
          <section className="flex flex-wrap items-center justify-between gap-3 rounded-card border border-danger-line bg-card px-5 py-4">
            <div className="flex flex-col">
              <span className="text-sm font-medium text-danger">정책 삭제</span>
              <span className="text-xs text-muted-foreground">부착된 프로젝트에서도 함께 빠집니다. 되돌릴 수 없습니다.</span>
            </div>
            <Button type="button" variant="destructive" disabled={deleting} onClick={() => setDeleteDialogOpen(true)}>
              <Trash2 className="h-4 w-4" />
              삭제
            </Button>
          </section>

          <ConfirmDialog
            open={deleteDialogOpen}
            onOpenChange={setDeleteDialogOpen}
            title="정책 삭제"
            description="이 정책을 정말 삭제하시겠습니까? 이 작업은 되돌릴 수 없습니다."
            confirmLabel="삭제"
            destructive
            busy={deleting}
            onConfirm={handleDelete}
          />
        </>
      )}
    </div>
  )
}

