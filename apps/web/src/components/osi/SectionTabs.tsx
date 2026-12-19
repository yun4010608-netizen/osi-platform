import type { ElementType } from 'react'
import { Link } from 'react-router-dom'
import { cn } from '@/lib/utils'

export interface SectionTab {
  key: string
  label: string
  to: string
  icon?: ElementType
}

interface SectionTabsProps {
  /** 스크린 리더용 이름 (예: "워크스페이스 탭") */
  label: string
  tabs: SectionTab[]
  current: string
  className?: string
}

/** 화면 안의 밑줄 탭 (워크스페이스·프로젝트 상세). 링크라 새 탭으로 열고 주소를 공유할 수 있다. */
export function SectionTabs({ label, tabs, current, className }: SectionTabsProps) {
  return (
    <nav aria-label={label} className={cn('flex gap-1 overflow-x-auto border-b', className)}>
      {tabs.map((tab) => {
        const Icon = tab.icon
        const active = tab.key === current
        return (
          <Link
            key={tab.key}
            to={tab.to}
            aria-current={active ? 'page' : undefined}
            className={cn(
              '-mb-px inline-flex h-11 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 text-sm transition-colors',
              active
                ? 'border-foreground font-semibold text-foreground'
                : 'border-transparent font-medium text-muted-foreground hover:text-foreground',
            )}
          >
            {Icon && <Icon className="h-4 w-4" strokeWidth={1.8} />}
            {tab.label}
          </Link>
        )
      })}
    </nav>
  )
}
