import { useState } from 'react'
import { ChevronDown, ChevronRight, Plus, X } from 'lucide-react'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { Badge } from '@/components/ui/badge'

export interface WorkspaceSettings {
  name: string
  description: string
  tags: string[]
  workingDirectory: string
  branch: string
  autoApply: boolean
  // VCS 트리거 설정
  triggerType: 'branch' | 'tag'
  triggerEnabled: boolean
  fileTriggerEnabled: boolean
  fileTriggerPatterns: string
  prTriggerEnabled: boolean
  autoApplyMode: 'disabled' | 'vcs' | 'all'
  includeSubmodules: boolean
}

interface WizardStepConfigureSettingsProps {
  value: WorkspaceSettings
  onChange: (settings: WorkspaceSettings) => void
}

export function WizardStepConfigureSettings({ value, onChange }: WizardStepConfigureSettingsProps) {
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [tagInput, setTagInput] = useState('')

  function update(partial: Partial<WorkspaceSettings>) {
    onChange({ ...value, ...partial })
  }

  function addTag() {
    const tag = tagInput.trim()
    if (tag && !value.tags.includes(tag)) {
      update({ tags: [...value.tags, tag] })
    }
    setTagInput('')
  }

  function removeTag(tag: string) {
    update({ tags: value.tags.filter(t => t !== tag) })
  }

  function handleTagKeyDown(e: React.KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault()
      addTag()
    }
  }

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-lg font-semibold">설정 구성</h2>
        <p className="text-sm text-muted-foreground">
          워크스페이스의 기본 설정을 구성하세요.
        </p>
      </div>

      <div className="max-w-lg space-y-4">
        {/* Workspace Name */}
        <div className="space-y-2">
          <Label htmlFor="ws-name">
            워크스페이스 이름 <span className="text-destructive">*</span>
          </Label>
          <Input
            id="ws-name"
            value={value.name}
            onChange={e => update({ name: e.target.value })}
            placeholder="my-workspace"
            required
          />
        </div>

        {/* Description */}
        <div className="space-y-2">
          <Label htmlFor="ws-desc">설명</Label>
          <Textarea
            id="ws-desc"
            value={value.description}
            onChange={e => update({ description: e.target.value })}
            placeholder="워크스페이스에 대한 설명을 입력하세요"
            rows={3}
          />
        </div>

        {/* Tags */}
        <div className="space-y-2">
          <Label>태그</Label>
          <div className="flex gap-2">
            <Input
              value={tagInput}
              onChange={e => setTagInput(e.target.value)}
              onKeyDown={handleTagKeyDown}
              placeholder="태그 입력 후 Enter"
              className="flex-1"
            />
            <Button type="button" variant="outline" size="sm" onClick={addTag} disabled={!tagInput.trim()}>
              <Plus className="mr-1 h-3 w-3" />
              추가
            </Button>
          </div>
          {value.tags.length > 0 && (
            <div className="flex flex-wrap gap-1.5 pt-1">
              {value.tags.map(tag => (
                <Badge key={tag} variant="secondary" className="gap-1">
                  {tag}
                  <button type="button" onClick={() => removeTag(tag)} className="ml-0.5 hover:text-destructive">
                    <X className="h-3 w-3" />
                  </button>
                </Badge>
              ))}
            </div>
          )}
        </div>

        {/* Advanced Options */}
        <div className="rounded-lg border">
          <button
            type="button"
            onClick={() => setAdvancedOpen(!advancedOpen)}
            className="flex w-full items-center justify-between p-4 text-sm font-medium hover:bg-accent/50"
          >
            고급 옵션
            {advancedOpen ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}
          </button>

          {advancedOpen && (
            <div className="space-y-4 border-t px-4 pb-4 pt-3">
              <div className="space-y-2">
                <Label htmlFor="ws-dir">Terraform 작업 디렉토리</Label>
                <Input
                  id="ws-dir"
                  value={value.workingDirectory}
                  onChange={e => update({ workingDirectory: e.target.value })}
                  placeholder="/"
                />
              </div>

              <div className="space-y-2">
                <Label htmlFor="ws-branch">VCS 브랜치</Label>
                <Input
                  id="ws-branch"
                  value={value.branch}
                  onChange={e => update({ branch: e.target.value })}
                  placeholder="main"
                />
              </div>

              <div className="flex items-center justify-between">
                <div>
                  <Label htmlFor="ws-auto-apply">Auto-apply</Label>
                  <p className="text-xs text-muted-foreground">Plan 성공 시 자동으로 Apply를 실행합니다.</p>
                </div>
                <Switch
                  id="ws-auto-apply"
                  checked={value.autoApply}
                  onCheckedChange={v => update({ autoApply: v })}
                />
              </div>

              {/* VCS 트리거 설정 */}
              <div className="space-y-2">
                <Label>트리거 타입</Label>
                <p className="text-xs text-muted-foreground">브랜치 push 또는 태그 push 시 트리거합니다.</p>
                <div className="flex gap-4" role="radiogroup" aria-label="트리거 타입">
                  <label className="flex items-center gap-2 text-sm cursor-pointer">
                    <input type="radio" name="wiz-trigger-type" value="branch" checked={value.triggerType === 'branch'} onChange={() => update({ triggerType: 'branch' })} />
                    Branch
                  </label>
                  <label className="flex items-center gap-2 text-sm cursor-pointer">
                    <input type="radio" name="wiz-trigger-type" value="tag" checked={value.triggerType === 'tag'} onChange={() => update({ triggerType: 'tag' })} />
                    Tag
                  </label>
                </div>
              </div>

              <div className="flex items-center justify-between">
                <div>
                  <Label htmlFor="ws-trigger-enabled">트리거 활성화</Label>
                  <p className="text-xs text-muted-foreground">VCS 이벤트 시 자동으로 Run을 생성합니다.</p>
                </div>
                <Switch
                  id="ws-trigger-enabled"
                  checked={value.triggerEnabled}
                  onCheckedChange={v => update({ triggerEnabled: v })}
                />
              </div>

              <div className="space-y-2">
                <div className="flex items-center justify-between">
                  <div>
                    <Label htmlFor="ws-file-trigger">파일 트리거</Label>
                    <p className="text-xs text-muted-foreground">특정 파일 변경 시에만 트리거합니다.</p>
                  </div>
                  <Switch
                    id="ws-file-trigger"
                    checked={value.fileTriggerEnabled}
                    onCheckedChange={v => update({ fileTriggerEnabled: v })}
                  />
                </div>
                {value.fileTriggerEnabled && (
                  <Textarea
                    data-testid="wiz-file-trigger-patterns"
                    value={value.fileTriggerPatterns}
                    onChange={e => update({ fileTriggerPatterns: e.target.value })}
                    placeholder={"modules/**/*.tf\nenvs/prod/**"}
                    rows={3}
                  />
                )}
              </div>

              <div className="flex items-center justify-between">
                <div>
                  <Label htmlFor="ws-pr-trigger">PR 트리거</Label>
                  <p className="text-xs text-muted-foreground">Pull Request 시 Speculative Plan을 실행합니다.</p>
                </div>
                <Switch
                  id="ws-pr-trigger"
                  checked={value.prTriggerEnabled}
                  onCheckedChange={v => update({ prTriggerEnabled: v })}
                />
              </div>

              <div className="space-y-2">
                <Label>Auto-apply 모드</Label>
                <p className="text-xs text-muted-foreground">Plan 성공 후 자동 Apply 실행 여부를 설정합니다.</p>
                <div className="flex gap-4" role="radiogroup" aria-label="Auto-apply 모드">
                  <label className="flex items-center gap-2 text-sm cursor-pointer">
                    <input type="radio" name="wiz-auto-apply-mode" value="disabled" checked={value.autoApplyMode === 'disabled'} onChange={() => update({ autoApplyMode: 'disabled' })} />
                    비활성화
                  </label>
                  <label className="flex items-center gap-2 text-sm cursor-pointer">
                    <input type="radio" name="wiz-auto-apply-mode" value="vcs" checked={value.autoApplyMode === 'vcs'} onChange={() => update({ autoApplyMode: 'vcs' })} />
                    VCS만
                  </label>
                  <label className="flex items-center gap-2 text-sm cursor-pointer">
                    <input type="radio" name="wiz-auto-apply-mode" value="all" checked={value.autoApplyMode === 'all'} onChange={() => update({ autoApplyMode: 'all' })} />
                    전체
                  </label>
                </div>
              </div>

              <div className="flex items-center justify-between">
                <div>
                  <Label htmlFor="ws-submodules">서브모듈 포함</Label>
                  <p className="text-xs text-muted-foreground">클론 시 Git 서브모듈을 함께 가져옵니다.</p>
                </div>
                <Switch
                  id="ws-submodules"
                  checked={value.includeSubmodules}
                  onCheckedChange={v => update({ includeSubmodules: v })}
                />
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
