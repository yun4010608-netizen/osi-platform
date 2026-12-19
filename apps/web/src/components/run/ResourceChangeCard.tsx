import { useId, useState } from 'react'
import { ChevronDown, ShieldAlert } from 'lucide-react'
import { cn } from '@/lib/utils'
import type { ResourceChange, AttributeChange } from '@/types'

/** CLI 와 같은 기호. 교체는 삭제 색을 쓴다 (리소스가 사라졌다 다시 생긴다). */
const ACTION_CONFIG: Record<ResourceChange['action'], { label: string; sign: string; tile: string; text: string }> = {
  create: { label: '추가', sign: '+', tile: 'bg-success-bg text-success', text: 'text-success' },
  update: { label: '변경', sign: '~', tile: 'bg-warning-bg text-warning', text: 'text-warning' },
  delete: { label: '삭제', sign: '−', tile: 'bg-danger-bg text-danger', text: 'text-danger' },
  replace: { label: '교체', sign: '±', tile: 'bg-danger-bg text-danger', text: 'text-danger' },
  'no-op': { label: '변경 없음', sign: '·', tile: 'bg-neutral-bg text-neutral', text: 'text-neutral' },
}

/** 드리프트(resource_drift)는 OpenTofu 밖에서 일어난 일이다: 바뀌었거나 지워졌다 */
const DRIFT_LABEL: Partial<Record<ResourceChange['action'], string>> = {
  update: '밖에서 바뀜',
  delete: '밖에서 삭제됨',
}

function formatValue(val: unknown): string {
  if (val === null || val === undefined) return 'null'
  if (typeof val === 'string') return `"${val}"`
  if (typeof val === 'object') return JSON.stringify(val, null, 2)
  return String(val)
}

function sameValue(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b)
}

/** 속성 한 줄: 속성 · 현재 · 변경 후. 바뀐 칸만 색을 칠한다. */
function AttributeRow({ change, action }: { change: AttributeChange; action: ResourceChange['action'] }) {
  const hidden = change.is_sensitive ? '(민감 값)' : null
  const before = action === 'create' ? null : hidden ?? formatValue(change.old_value)
  const after =
    action === 'delete'
      ? null
      : change.is_computed
        ? '(Apply 후 확정)'
        : hidden ?? formatValue(change.new_value)
  const changed = action === 'create' || action === 'delete' || change.is_computed || !sameValue(change.old_value, change.new_value)

  return (
    <tr className="border-t border-line-soft align-top dark:border-border">
      <td className="px-3 py-2 break-all">{change.attribute}</td>
      <td
        className={cn(
          'whitespace-pre-wrap break-all px-3 py-2',
          before == null ? 'text-muted-foreground' : changed ? 'bg-danger-bg/60 text-danger' : 'text-ink-2 dark:text-muted-foreground',
        )}
      >
        {before ?? '—'}
      </td>
      <td
        className={cn(
          'whitespace-pre-wrap break-all px-3 py-2',
          after == null || change.is_computed
            ? 'text-muted-foreground'
            : changed
              ? 'bg-success-bg/60 text-success'
              : 'text-ink-2 dark:text-muted-foreground',
        )}
      >
        {after ?? '—'}
      </td>
    </tr>
  )
}

interface ResourceChangeCardProps {
  change: ResourceChange
  defaultOpen?: boolean
  /** 드리프트 항목: 동작 이름과 비교 칸을 저장된 state · 지금 실제로 바꾼다 */
  drift?: boolean
  /** 동작 옆에 붙이는 짧은 설명 */
  note?: string
}

/** 리소스 변경 한 줄 (기호 · 주소 · 동작). 속성이 있으면 펼쳐서 현재/변경 후를 비교한다. */
export function ResourceChangeCard({ change, defaultOpen = false, drift = false, note }: ResourceChangeCardProps) {
  const action = ACTION_CONFIG[change.action]
  const label = (drift && DRIFT_LABEL[change.action]) || action.label
  const attrs = change.attribute_changes ?? []
  const hasAttrs = attrs.length > 0
  const [open, setOpen] = useState(defaultOpen)
  const panelId = useId()

  const head = (
    <>
      <span
        aria-hidden="true"
        className={cn('flex h-[22px] w-[26px] flex-none items-center justify-center rounded-[5px] font-mono text-[13px] font-bold', action.tile)}
      >
        {action.sign}
      </span>
      <span className="min-w-0 flex-[1_1_260px] break-all font-mono text-[13px]">{change.address}</span>
      <span className={cn('text-xs font-semibold', action.text)}>
        {label}
        {change.action === 'update' && hasAttrs ? ` · 속성 ${attrs.length}` : ''}
      </span>
      {note && <span className="text-xs text-muted-foreground">{note}</span>}
      {change.is_security_sensitive && (
        <span className="inline-flex items-center gap-1 rounded px-2 py-px text-xs font-medium text-policy bg-policy-bg">
          <ShieldAlert className="h-3 w-3" strokeWidth={2.2} aria-hidden="true" />
          보안 민감
        </span>
      )}
    </>
  )

  if (!hasAttrs) {
    return <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-5 py-3.5">{head}</div>
  }

  return (
    <div>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={panelId}
        onClick={() => setOpen(!open)}
        className="flex w-full flex-wrap items-center gap-x-3 gap-y-2 px-5 py-3.5 text-left hover:bg-muted/60"
      >
        {head}
        <ChevronDown
          className={cn('h-4 w-4 flex-none text-muted-foreground transition-transform', open && 'rotate-180')}
          strokeWidth={2}
          aria-hidden="true"
        />
      </button>
      {open && (
        <div id={panelId} className="mx-5 mb-4 overflow-x-auto rounded-lg border border-line-soft dark:border-border">
          <table className="w-full min-w-[520px] border-collapse font-mono text-[12.5px]">
            <thead>
              <tr className="bg-muted text-left font-sans text-xs text-muted-foreground">
                <th scope="col" className="px-3 py-2 font-medium">속성</th>
                <th scope="col" className="px-3 py-2 font-medium">{drift ? '저장된 state' : '현재'}</th>
                <th scope="col" className="px-3 py-2 font-medium">{drift ? '지금 실제' : '변경 후'}</th>
              </tr>
            </thead>
            <tbody>
              {attrs.map((attr) => (
                <AttributeRow key={attr.attribute} change={attr} action={change.action} />
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
