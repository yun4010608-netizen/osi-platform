import type { Variable } from '@/types'

/** HCL 변수인가 (서버는 variable_type 으로 알려 준다) */
function isHclVariable(v: Pick<Variable, 'variable_type' | 'hcl'>): boolean {
  return v.variable_type === 'hcl' || !!v.hcl
}

/** 변수 종류 칩: Terraform / 환경 변수 (+ HCL) */
export function VariableKindChips({ v }: { v: Variable }) {
  return (
    <span className="inline-flex flex-wrap gap-1">
      <span className="rounded bg-secondary px-1.5 py-px font-mono text-[11.5px] text-ink-2 dark:text-muted-foreground">
        {v.category === 'terraform' ? 'Terraform' : '환경 변수'}
      </span>
      {isHclVariable(v) && (
        <span className="rounded bg-info-bg px-1.5 py-px font-mono text-[11.5px] text-info">HCL</span>
      )}
    </span>
  )
}

/** 변수 값: 민감 값은 가리고 표시만 */
export function VariableValueCell({ v }: { v: Variable }) {
  if (v.sensitive) {
    return (
      <span className="inline-flex items-center gap-2">
        <span className="font-mono text-muted-foreground">••••••••</span>
        <span className="rounded bg-policy-bg px-1.5 py-px text-[11.5px] font-medium text-policy">민감</span>
      </span>
    )
  }
  return <span className="break-all font-mono">{v.value || '—'}</span>
}
