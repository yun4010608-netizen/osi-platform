import { GitBranch, Terminal } from 'lucide-react'
import { cn } from '@/lib/utils'

export type WorkflowType = 'vcs' | 'cli'

interface WizardStepChooseTypeProps {
  value: WorkflowType | null
  onChange: (type: WorkflowType) => void
}

const options: { type: WorkflowType; icon: typeof GitBranch; title: string; desc: string }[] = [
  {
    type: 'vcs',
    icon: GitBranch,
    title: 'VCS 연동',
    desc: '저장소 코드가 바뀌면 Plan 을 자동으로 실행합니다. 적용은 승인이나 워크스페이스의 자동 적용 설정을 따릅니다.',
  },
  {
    type: 'cli',
    icon: Terminal,
    title: 'CLI · API',
    desc: '`tofu login` 뒤 CLI 나 API 로 Run 을 직접 시작합니다.',
  },
]

export function WizardStepChooseType({ value, onChange }: WizardStepChooseTypeProps) {
  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-lg font-semibold">워크플로우 유형 선택</h2>
        <p className="text-sm text-muted-foreground">
          워크스페이스에서 사용할 워크플로우 유형을 선택하세요.
        </p>
      </div>

      <div className="grid gap-4 sm:grid-cols-2">
        {options.map(opt => (
          <button
            key={opt.type}
            type="button"
            onClick={() => onChange(opt.type)}
            className={cn(
              'flex flex-col items-start gap-3 rounded-lg border-2 p-6 text-left transition-colors hover:bg-accent/50',
              value === opt.type ? 'border-primary bg-primary/5' : 'border-border',
            )}
          >
            <opt.icon className={cn('h-8 w-8', value === opt.type ? 'text-primary' : 'text-muted-foreground')} />
            <div>
              <h3 className="font-semibold">{opt.title}</h3>
              <p className="mt-1 text-sm text-muted-foreground">{opt.desc}</p>
            </div>
          </button>
        ))}
      </div>
    </div>
  )
}
