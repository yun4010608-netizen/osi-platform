import { AlertCircle, Github, RefreshCw } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import type { VCSProvider } from '@/types'

// Re-export for backward compatibility (CreateWorkspacePage imports this)
export type { VCSProvider }

interface WizardStepConnectVCSProps {
  value: string | null
  onChange: (providerId: string) => void
  providers: VCSProvider[]
  loading: boolean
  error: string | null
  onRetry: () => void
}

function ProviderCardSkeleton() {
  return (
    <div className="flex flex-col items-center gap-3 rounded-lg border-2 border-border p-6">
      <Skeleton className="h-10 w-10 rounded-full" />
      <div className="w-full space-y-2 text-center">
        <Skeleton className="mx-auto h-4 w-24" />
        <Skeleton className="mx-auto h-3 w-32" />
        <Skeleton className="mx-auto h-5 w-16" />
      </div>
    </div>
  )
}

export function WizardStepConnectVCS({
  value,
  onChange,
  providers,
  loading,
  error,
  onRetry,
}: WizardStepConnectVCSProps) {
  const selectedProvider = providers.find(p => p.id === value)
  const showInstallWarning =
    selectedProvider && selectedProvider.installation_id === null

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-lg font-semibold">VCS 프로바이더 연결</h2>
        <p className="text-sm text-muted-foreground">
          버전 관리 시스템 프로바이더를 선택하세요.
        </p>
      </div>

      {/* Loading */}
      {loading && (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <ProviderCardSkeleton />
          <ProviderCardSkeleton />
          <ProviderCardSkeleton />
        </div>
      )}

      {/* Error */}
      {!loading && error && (
        <div className="flex flex-col items-center gap-4 rounded-lg border border-destructive/50 bg-destructive/10 p-8 text-center">
          <AlertCircle className="h-8 w-8 text-destructive" />
          <p className="text-sm text-destructive">{error}</p>
          <Button variant="outline" size="sm" onClick={onRetry}>
            <RefreshCw className="mr-1 h-4 w-4" />
            다시 시도
          </Button>
        </div>
      )}

      {/* Empty */}
      {!loading && !error && providers.length === 0 && (
        <div className="flex flex-col items-center gap-2 rounded-lg border border-border p-8 text-center">
          <Github className="h-10 w-10 text-muted-foreground" />
          <p className="text-sm font-medium">등록된 VCS Provider가 없습니다</p>
          <p className="text-xs text-muted-foreground">
            관리자에게 VCS Provider 등록을 요청하세요.
          </p>
        </div>
      )}

      {/* Provider cards */}
      {!loading && !error && providers.length > 0 && (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {providers.map(provider => {
            const isSelected = value === provider.id
            const installed = provider.installation_id !== null

            return (
              <button
                key={provider.id}
                type="button"
                onClick={() => onChange(provider.id)}
                className={cn(
                  'flex flex-col items-center gap-3 rounded-lg border-2 p-6 text-center transition-colors hover:bg-accent/50',
                  isSelected
                    ? 'border-primary bg-primary/5'
                    : 'border-border',
                )}
              >
                <Github
                  className={cn(
                    'h-10 w-10',
                    isSelected ? 'text-primary' : 'text-muted-foreground',
                  )}
                />
                <div className="space-y-1">
                  <h3 className="font-semibold">{provider.name}</h3>
                  <p className="text-xs text-muted-foreground">
                    {provider.app_name}
                  </p>
                  <Badge variant={installed ? 'default' : 'secondary'}>
                    {installed ? '설치됨' : '미설치'}
                  </Badge>
                </div>
              </button>
            )
          })}
        </div>
      )}

      {/* Warning for provider without installation */}
      {showInstallWarning && (
        <div className="flex items-start gap-2 rounded-lg border border-yellow-500/50 bg-yellow-500/10 p-3">
          <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-yellow-600" />
          <p className="text-sm text-yellow-700 dark:text-yellow-400">
            선택한 VCS Provider에 GitHub App이 설치되지 않아 저장소 목록을 조회할 수 없습니다.
          </p>
        </div>
      )}
    </div>
  )
}
