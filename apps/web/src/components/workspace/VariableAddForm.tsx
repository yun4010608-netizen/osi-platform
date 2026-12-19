import { useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'
import { getApiErrorMessage } from '@/utils/api-error'
import type { VariableCreate } from '@/types'

type VariableType = NonNullable<VariableCreate['variable_type']>

interface VariableAddFormProps {
  onSubmit: (data: VariableCreate) => Promise<void>
  onCancel: () => void
}

/** 변수 추가 (화면 안 폼): 키 · 값 · 타입 · 종류 · 민감 값 */
export function VariableAddForm({ onSubmit, onCancel }: VariableAddFormProps) {
  const [key, setKey] = useState('')
  const [value, setValue] = useState('')
  const [variableType, setVariableType] = useState<VariableType>('string')
  const [category, setCategory] = useState<'terraform' | 'env'>('terraform')
  const [sensitive, setSensitive] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!key.trim()) return
    setSaving(true)
    setError(null)
    try {
      await onSubmit({ key: key.trim(), value, category, variable_type: variableType, sensitive })
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '변수를 저장할 수 없습니다.'))
    } finally {
      setSaving(false)
    }
  }

  const kinds: { key: 'terraform' | 'env'; label: string }[] = [
    { key: 'terraform', label: 'Terraform 변수' },
    { key: 'env', label: '환경 변수' },
  ]

  return (
    <form aria-labelledby="var-add" onSubmit={handleSubmit} className="flex flex-col gap-4 rounded-card border bg-card p-5">
      <h2 id="var-add" className="text-[15px] font-semibold">변수 추가</h2>
      <div className="grid gap-3 md:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_160px]">
        <div className="flex flex-col gap-1.5">
          <label className="text-[13px] font-medium" htmlFor="var-key">키</label>
          <Input
            id="var-key"
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder="VARIABLE_NAME"
            required
            className="font-mono"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <label className="text-[13px] font-medium" htmlFor="var-value">값</label>
          <Input
            id="var-value"
            value={value}
            onChange={(e) => setValue(e.target.value)}
            placeholder="변수 값을 입력하세요"
            type={sensitive ? 'password' : 'text'}
            autoComplete="off"
            className="font-mono"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <label className="text-[13px] font-medium" htmlFor="var-type">타입</label>
          <select
            id="var-type"
            value={variableType}
            onChange={(e) => setVariableType(e.target.value as VariableType)}
            className="h-10 rounded-lg border border-input bg-card px-3 text-sm"
          >
            <option value="string">string</option>
            <option value="number">number</option>
            <option value="boolean">bool</option>
            <option value="hcl">hcl</option>
          </select>
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-4">
          <div role="radiogroup" aria-label="변수 종류" className="inline-flex gap-0.5 rounded-[9px] bg-secondary p-[3px]">
            {kinds.map((kind) => (
              <button
                key={kind.key}
                type="button"
                role="radio"
                aria-checked={category === kind.key}
                onClick={() => setCategory(kind.key)}
                className={cn(
                  'h-8 rounded-[7px] px-3.5 text-[13px]',
                  category === kind.key ? 'bg-card font-semibold shadow-sm' : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {kind.label}
              </button>
            ))}
          </div>
          <span className="flex items-center gap-2 text-[13px] text-ink-2 dark:text-muted-foreground">
            <Switch id="var-sensitive" checked={sensitive} onCheckedChange={setSensitive} aria-label="민감 값" />
            <label htmlFor="var-sensitive">민감 값 — 저장 후 다시 볼 수 없음</label>
          </span>
        </div>
        <div className="flex gap-2">
          <Button type="button" variant="outline" onClick={onCancel} disabled={saving}>
            취소
          </Button>
          <Button type="submit" disabled={saving || !key.trim()}>
            {saving ? '추가 중...' : '추가'}
          </Button>
        </div>
      </div>
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
    </form>
  )
}
