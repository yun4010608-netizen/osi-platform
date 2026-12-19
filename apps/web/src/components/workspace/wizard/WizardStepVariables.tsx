import { useState } from 'react'
import { Plus, Trash2, Eye, EyeOff } from 'lucide-react'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'

export interface WizardVariable {
  key: string
  value: string
  sensitive: boolean
}

interface WizardStepVariablesProps {
  variables: WizardVariable[]
  onChange: (variables: WizardVariable[]) => void
}

export function WizardStepVariables({ variables, onChange }: WizardStepVariablesProps) {
  const [key, setKey] = useState('')
  const [value, setValue] = useState('')
  const [sensitive, setSensitive] = useState(false)
  const [revealedKeys, setRevealedKeys] = useState<Set<string>>(new Set())

  function addVariable() {
    if (!key.trim()) return
    if (variables.some(v => v.key === key.trim())) return
    onChange([...variables, { key: key.trim(), value, sensitive }])
    setKey('')
    setValue('')
    setSensitive(false)
  }

  function removeVariable(varKey: string) {
    onChange(variables.filter(v => v.key !== varKey))
    setRevealedKeys(prev => {
      const next = new Set(prev)
      next.delete(varKey)
      return next
    })
  }

  function toggleReveal(varKey: string) {
    setRevealedKeys(prev => {
      const next = new Set(prev)
      if (next.has(varKey)) next.delete(varKey)
      else next.add(varKey)
      return next
    })
  }

  function handleKeyDown(e: React.KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault()
      addVariable()
    }
  }

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-lg font-semibold">변수 설정</h2>
        <p className="text-sm text-muted-foreground">
          워크스페이스에서 사용할 변수를 추가하세요. 이 단계는 선택 사항입니다.
        </p>
      </div>

      {/* Add variable form */}
      <div className="max-w-2xl rounded-lg border p-4">
        <div className="grid gap-3 sm:grid-cols-[1fr_1fr_auto_auto]">
          <div className="space-y-1">
            <Label htmlFor="var-key" className="text-xs">키</Label>
            <Input
              id="var-key"
              value={key}
              onChange={e => setKey(e.target.value)}
              onKeyDown={handleKeyDown}
              placeholder="VARIABLE_NAME"
              className="h-9"
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="var-value" className="text-xs">값</Label>
            <Input
              id="var-value"
              value={value}
              onChange={e => setValue(e.target.value)}
              onKeyDown={handleKeyDown}
              placeholder="값 입력"
              type={sensitive ? 'password' : 'text'}
              className="h-9"
            />
          </div>
          <div className="flex flex-col items-center gap-1">
            <Label className="text-xs">민감</Label>
            <Switch checked={sensitive} onCheckedChange={setSensitive} className="mt-1" />
          </div>
          <div className="flex items-end">
            <Button type="button" size="sm" onClick={addVariable} disabled={!key.trim()}>
              <Plus className="mr-1 h-3 w-3" />
              추가
            </Button>
          </div>
        </div>
      </div>

      {/* Variable list */}
      {variables.length > 0 && (
        <div className="max-w-2xl overflow-hidden rounded-lg border">
          <table className="w-full text-sm">
            <thead className="border-b bg-muted/50">
              <tr>
                <th className="px-4 py-2 text-left font-medium">키</th>
                <th className="px-4 py-2 text-left font-medium">값</th>
                <th className="px-4 py-2 text-right font-medium">작업</th>
              </tr>
            </thead>
            <tbody>
              {variables.map(v => (
                <tr key={v.key} className="border-b last:border-0">
                  <td className="px-4 py-2 font-mono text-xs">{v.key}</td>
                  <td className="px-4 py-2 text-xs">
                    {v.sensitive && !revealedKeys.has(v.key) ? (
                      <span className="text-muted-foreground">•••••••</span>
                    ) : (
                      <span>{v.value || <span className="text-muted-foreground">-</span>}</span>
                    )}
                  </td>
                  <td className="px-4 py-2 text-right">
                    <div className="flex items-center justify-end gap-1">
                      {v.sensitive && (
                        <Button
                          type="button"
                          size="icon"
                          variant="ghost"
                          className="h-7 w-7"
                          onClick={() => toggleReveal(v.key)}
                        >
                          {revealedKeys.has(v.key) ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
                        </Button>
                      )}
                      <Button
                        type="button"
                        size="icon"
                        variant="ghost"
                        className="h-7 w-7 text-destructive"
                        onClick={() => removeVariable(v.key)}
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
