import { Check } from 'lucide-react'
import { cn } from '@/lib/utils'

export interface StepInfo {
  label: string
  description?: string
}

interface WizardStepperProps {
  steps: StepInfo[]
  currentStep: number
  completedSteps: Set<number>
}

/** 만들기 단계 (세로). 끝난 단계는 고른 값을 설명으로 보여 준다. */
export function WizardStepper({ steps, currentStep, completedSteps }: WizardStepperProps) {
  return (
    <nav aria-label="만들기 단계">
      <ol className="flex flex-col gap-1">
        {steps.map((step, index) => {
          const isCompleted = completedSteps.has(index)
          const isCurrent = index === currentStep
          return (
            <li
              key={index}
              aria-current={isCurrent ? 'step' : undefined}
              className={cn('flex items-start gap-3 rounded-lg px-3 py-2.5', isCurrent && 'bg-card shadow-sm ring-1 ring-border')}
            >
              <span
                className={cn(
                  'mt-px flex h-6 w-6 flex-none items-center justify-center rounded-full font-mono text-xs font-semibold',
                  isCompleted && 'bg-foreground text-signal',
                  isCurrent && 'bg-foreground text-background',
                  !isCompleted && !isCurrent && 'border border-input text-muted-foreground',
                )}
              >
                {isCompleted ? <Check className="h-3 w-3" strokeWidth={3} aria-hidden="true" /> : index + 1}
              </span>
              <span className="flex min-w-0 flex-col">
                <span className={cn('text-sm', isCurrent ? 'font-semibold' : 'font-medium', !isCompleted && !isCurrent && 'text-muted-foreground')}>
                  {step.label}
                  {isCompleted && <span className="sr-only"> (끝남)</span>}
                </span>
                {step.description && <span className="truncate text-xs text-muted-foreground">{step.description}</span>}
              </span>
            </li>
          )
        })}
      </ol>
    </nav>
  )
}
