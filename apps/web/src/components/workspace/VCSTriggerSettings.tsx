import { useState, useEffect } from 'react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { Skeleton } from '@/components/ui/skeleton'
import { workspaceApi } from '@/services/workspace-api'
import type { VCSTriggerSetting, VCSTriggerSettingUpdate } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface VCSTriggerSettingsProps {
  workspaceId: string
  hasVCSProvider: boolean
}

/** VCS 트리거 설정 컴포넌트 (Req 9.1–9.7) */
export function VCSTriggerSettings({ workspaceId, hasVCSProvider }: VCSTriggerSettingsProps) {
  const [settings, setSettings] = useState<VCSTriggerSetting | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [saveSuccess, setSaveSuccess] = useState(false)

  // Local form state
  const [triggerType, setTriggerType] = useState<'branch' | 'tag'>('branch')
  const [triggerEnabled, setTriggerEnabled] = useState(true)
  const [fileTriggerEnabled, setFileTriggerEnabled] = useState(false)
  const [fileTriggerPatterns, setFileTriggerPatterns] = useState('')
  const [prTriggerEnabled, setPrTriggerEnabled] = useState(true)
  const [includeSubmodules, setIncludeSubmodules] = useState(false)

  useEffect(() => {
    if (!hasVCSProvider) {
      setLoading(false)
      return
    }
    async function load() {
      setLoading(true)
      setError(null)
      try {
        const { data } = await workspaceApi.getVCSTrigger(workspaceId)
        setSettings(data)
        setTriggerType(data.trigger_type)
        setTriggerEnabled(data.trigger_enabled)
        setFileTriggerEnabled(data.file_trigger_enabled)
        setFileTriggerPatterns(data.file_trigger_patterns.join('\n'))
        setPrTriggerEnabled(data.pr_trigger_enabled)
        setIncludeSubmodules(data.include_submodules)
      } catch (err: unknown) {
        setError(getApiErrorMessage(err, 'VCS 트리거 설정을 불러올 수 없습니다.'))
      } finally {
        setLoading(false)
      }
    }
    load()
  }, [workspaceId, hasVCSProvider])

  // Req 9.6: vcs_provider_id 없으면 숨김
  if (!hasVCSProvider) return null

  async function handleSave() {
    setSaving(true)
    setError(null)
    setFieldErrors({})
    setSaveSuccess(false)

    const patterns = fileTriggerPatterns
      .split('\n')
      .map(p => p.trim())
      .filter(Boolean)

    const payload: VCSTriggerSettingUpdate = {
      trigger_type: triggerType,
      trigger_enabled: triggerEnabled,
      file_trigger_enabled: fileTriggerEnabled,
      file_trigger_patterns: patterns,
      pr_trigger_enabled: prTriggerEnabled,
      include_submodules: includeSubmodules,
    }

    try {
      const { data } = await workspaceApi.updateVCSTrigger(workspaceId, payload)
      setSettings(data)
      setSaveSuccess(true)
    } catch (err: unknown) {
      const axiosErr = err as { response?: { status?: number; data?: { detail?: Array<{ loc?: string[]; msg: string }> } } }
      const status = axiosErr.response?.status
      if (status === 422) {
        // Req 9.4: 필드별 에러 메시지
        const details = axiosErr.response?.data?.detail
        if (Array.isArray(details)) {
          const errs: Record<string, string> = {}
          for (const d of details) {
            const field = d.loc?.[d.loc.length - 1] || 'unknown'
            errs[field] = d.msg
          }
          setFieldErrors(errs)
        } else {
          setError('유효성 검증에 실패했습니다.')
        }
      } else {
        setError(getApiErrorMessage(err, '설정을 저장할 수 없습니다.'))
      }
    } finally {
      setSaving(false)
    }
  }

  // Req 9.5: 로딩 중 스켈레톤
  if (loading) {
    return (
      <div data-testid="vcs-trigger-loading" className="rounded-card border bg-card p-6">
        <h2 className="mb-4 text-base font-semibold">VCS · 트리거</h2>
        <div className="space-y-3">
          {[1, 2, 3, 4].map(i => <Skeleton key={i} className="h-8 w-full" />)}
        </div>
      </div>
    )
  }

  if (error && !settings) {
    return (
      <div className="rounded-card border bg-card p-6">
        <h2 className="mb-3 text-base font-semibold">VCS · 트리거</h2>
        <p role="alert" className="text-sm text-danger">{error}</p>
        <Button variant="outline" size="sm" className="mt-3" onClick={() => window.location.reload()}>
          다시 시도
        </Button>
      </div>
    )
  }

  const switchRow = (id: string, label: string, hint: string, checked: boolean, onChange: (v: boolean) => void) => (
    <div className="flex items-center justify-between gap-4 px-4 py-3">
      <div className="flex min-w-0 flex-col">
        <Label htmlFor={id}>{label}</Label>
        <span className="text-xs text-muted-foreground">{hint}</span>
      </div>
      <Switch id={id} checked={checked} onCheckedChange={onChange} />
    </div>
  )

  return (
    <div data-testid="vcs-trigger-settings" className="flex flex-col gap-5 rounded-card border bg-card p-6">
      <h2 className="text-base font-semibold">VCS · 트리거</h2>

      {/* 트리거 대상: Branch · Tag */}
      <div className="flex flex-col gap-1.5">
        <span id="trigger-type-label" className="text-sm font-medium">트리거 대상</span>
        <div role="radiogroup" aria-labelledby="trigger-type-label" className="inline-flex w-fit gap-0.5 rounded-[9px] bg-secondary p-[3px]">
          {(['branch', 'tag'] as const).map((value) => (
            <label
              key={value}
              className={cn(
                'flex h-8 cursor-pointer items-center rounded-[7px] px-3.5 text-[13px]',
                triggerType === value ? 'bg-card font-semibold shadow-sm' : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <input
                type="radio"
                name="trigger-type"
                value={value}
                checked={triggerType === value}
                onChange={() => setTriggerType(value)}
                className="sr-only"
              />
              {value === 'branch' ? 'Branch' : 'Tag'}
            </label>
          ))}
        </div>
        <span className="text-xs text-muted-foreground">브랜치 push 또는 태그 push 때 트리거합니다</span>
        {fieldErrors.trigger_type && <p className="text-xs text-danger">{fieldErrors.trigger_type}</p>}
      </div>

      <div className="flex flex-col divide-y rounded-inner border">
        {switchRow('trigger-enabled', 'push 시 자동 Plan', '조건에 맞는 push 가 오면 Run 을 큐에 넣습니다', triggerEnabled, setTriggerEnabled)}
        <div>
          {switchRow('file-trigger', '파일 경로 패턴', '패턴에 맞는 파일이 바뀐 push 만 트리거합니다', fileTriggerEnabled, setFileTriggerEnabled)}
          {fileTriggerEnabled && (
            <div className="flex flex-col gap-1 px-4 pb-3">
              <Textarea
                data-testid="file-trigger-patterns"
                aria-label="파일 경로 패턴"
                value={fileTriggerPatterns}
                onChange={e => setFileTriggerPatterns(e.target.value)}
                placeholder={"modules/**/*.tf\nenvs/prod/**"}
                rows={3}
                className="font-mono text-[13px]"
              />
              <p className="text-xs text-muted-foreground">한 줄에 하나의 glob 패턴 (예: *.tf, modules/**)</p>
              {fieldErrors.file_trigger_patterns && <p className="text-xs text-danger">{fieldErrors.file_trigger_patterns}</p>}
            </div>
          )}
        </div>
        {switchRow('pr-trigger', 'Pull Request Speculative Plan', 'PR 을 만들거나 고칠 때마다 Plan 만 실행합니다', prTriggerEnabled, setPrTriggerEnabled)}
        {switchRow('include-submodules', 'Git 서브모듈 포함', '클론할 때 서브모듈을 함께 가져옵니다', includeSubmodules, setIncludeSubmodules)}
      </div>

      <p className="text-xs text-muted-foreground">자동 적용과 승인은 아래 「적용 · 승인」에서 정합니다.</p>

      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      {saveSuccess && <p className="text-sm text-success">설정이 저장되었습니다.</p>}

      <div className="flex justify-end">
        <Button onClick={handleSave} disabled={saving}>
          {saving ? '저장 중...' : '트리거 설정 저장'}
        </Button>
      </div>
    </div>
  )
}
