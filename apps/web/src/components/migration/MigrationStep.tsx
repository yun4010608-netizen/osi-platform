import { useId, type ReactNode } from 'react'

interface MigrationStepProps {
  title: string
  description: ReactNode
  children: ReactNode
}

/** 마이그레이션 단계 카드: 제목 · 설명 · 내용 */
export function MigrationStep({ title, description, children }: MigrationStepProps) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="flex flex-col gap-4 rounded-card border bg-card p-5">
      <div className="flex flex-col gap-0.5">
        <h2 id={id} className="text-base font-semibold">{title}</h2>
        <p className="text-[13px] text-muted-foreground">{description}</p>
      </div>
      {children}
    </section>
  )
}
