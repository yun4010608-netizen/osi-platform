import { ChevronRight, Github } from 'lucide-react'
import { cn } from '@/lib/utils'
import type { VCSProvider } from '@/types'
import { serverTime } from '@/lib/run-display'

interface VCSProviderCardProps {
  provider: VCSProvider
  onClick: () => void
}

/** VCS 프로바이더 한 줄: 이름 · GitHub App · 앱 이름 · 등록일 · 설치 상태. 누르면 편집으로 */
export function VCSProviderCard({ provider, onClick }: VCSProviderCardProps) {
  const installed = provider.installation_id != null

  return (
    <button
      type="button"
      onClick={onClick}
      className="flex w-full flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5 text-left hover:bg-muted/60"
    >
      <span aria-hidden="true" className="flex h-9 w-9 flex-none items-center justify-center rounded-lg bg-foreground text-background">
        <Github className="h-4 w-4" />
      </span>
      <span className="flex min-w-0 flex-[1_1_240px] flex-col">
        <span className="truncate text-sm font-semibold">{provider.name}</span>
        <span className="truncate text-xs text-muted-foreground">
          GitHub App · <span className="font-mono">{provider.app_name}</span> · {new Date(serverTime(provider.created_at)).toLocaleDateString()}
        </span>
      </span>
      <span
        className={cn(
          'inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-semibold',
          installed ? 'bg-success-bg text-success' : 'bg-warning-bg text-warning',
        )}
      >
        <span aria-hidden="true" className={cn('h-1.5 w-1.5 rounded-full', installed ? 'bg-success' : 'bg-warning-dot')} />
        {installed ? '설치됨' : '미설치'}
      </span>
      <ChevronRight className="h-4 w-4 flex-none text-muted-foreground" aria-hidden="true" />
    </button>
  )
}
