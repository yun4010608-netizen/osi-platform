import { useState, useEffect, useRef, useCallback } from 'react'
import { AlertCircle, GitBranch, Lock, Globe, RefreshCw, Search } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { adminApi } from '@/services/admin-api'
import type { GitHubRepo } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface WizardStepChooseRepoProps {
  providerId: string | null
  value: string   // 선택된 repo URL
  branch: string
  onChange: (url: string, branch: string) => void
}

function RepoItemSkeleton() {
  return (
    <div className="flex items-center gap-4 rounded-lg border border-border p-4">
      <div className="flex-1 space-y-2">
        <Skeleton className="h-4 w-48" />
        <Skeleton className="h-3 w-64" />
      </div>
      <Skeleton className="h-5 w-14" />
    </div>
  )
}

export function WizardStepChooseRepo({
  providerId,
  value,
  branch,
  onChange,
}: WizardStepChooseRepoProps) {
  const [manualMode, setManualMode] = useState(false)
  const [repos, setRepos] = useState<GitHubRepo[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [search, setSearch] = useState('')
  const debounceRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  const fetchRepos = useCallback(async (searchTerm?: string) => {
    if (!providerId) return
    setLoading(true)
    setError(null)
    try {
      const { data } = await adminApi.getVCSProviderRepos(
        providerId,
        searchTerm || undefined,
      )
      setRepos(data)
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '저장소 목록을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [providerId])

  // Fetch repos when providerId changes
  useEffect(() => {
    if (providerId && !manualMode) {
      setSearch('')
      fetchRepos()
    }
  }, [providerId, manualMode, fetchRepos])

  // Debounced search
  useEffect(() => {
    if (manualMode || !providerId) return

    if (debounceRef.current) {
      clearTimeout(debounceRef.current)
    }

    debounceRef.current = setTimeout(() => {
      fetchRepos(search)
    }, 300)

    return () => {
      if (debounceRef.current) {
        clearTimeout(debounceRef.current)
      }
    }
  }, [search, manualMode, providerId, fetchRepos])

  // No provider selected
  if (!providerId) {
    return (
      <div className="space-y-6">
        <div>
          <h2 className="text-lg font-semibold">저장소 선택</h2>
          <p className="text-sm text-muted-foreground">
            연결할 VCS 저장소를 선택하세요.
          </p>
        </div>
        <div className="flex flex-col items-center gap-2 rounded-lg border border-border p-8 text-center">
          <AlertCircle className="h-8 w-8 text-muted-foreground" />
          <p className="text-sm font-medium">VCS Provider를 먼저 선택하세요</p>
          <p className="text-xs text-muted-foreground">
            이전 단계에서 VCS Provider를 선택한 후 저장소를 선택할 수 있습니다.
          </p>
        </div>
      </div>
    )
  }

  return (
    <div className="space-y-6">
      <div className="flex items-start justify-between">
        <div>
          <h2 className="text-lg font-semibold">저장소 선택</h2>
          <p className="text-sm text-muted-foreground">
            연결할 VCS 저장소를 선택하세요.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Label htmlFor="manual-mode" className="text-sm">
            직접 입력
          </Label>
          <Switch
            id="manual-mode"
            checked={manualMode}
            onCheckedChange={setManualMode}
          />
        </div>
      </div>

      {/* Manual URL input mode */}
      {manualMode && (
        <div className="max-w-lg space-y-4">
          <div className="space-y-2">
            <Label htmlFor="repo-url">저장소 URL</Label>
            <Input
              id="repo-url"
              value={value}
              onChange={e => onChange(e.target.value, branch)}
              placeholder="https://github.com/org/repo"
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="repo-branch">브랜치</Label>
            <Input
              id="repo-branch"
              value={branch}
              onChange={e => onChange(value, e.target.value)}
              placeholder="main"
            />
          </div>
        </div>
      )}

      {/* Repository list mode */}
      {!manualMode && (
        <>
          {/* Search */}
          <div className="relative max-w-md">
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              placeholder="저장소 검색..."
              value={search}
              onChange={e => setSearch(e.target.value)}
              className="pl-9"
            />
          </div>

          {/* Loading */}
          {loading && (
            <div className="space-y-3">
              <RepoItemSkeleton />
              <RepoItemSkeleton />
              <RepoItemSkeleton />
            </div>
          )}

          {/* Error */}
          {!loading && error && (
            <div className="flex flex-col items-center gap-4 rounded-lg border border-destructive/50 bg-destructive/10 p-8 text-center">
              <AlertCircle className="h-8 w-8 text-destructive" />
              <p className="text-sm text-destructive">{error}</p>
              <Button
                variant="outline"
                size="sm"
                onClick={() => fetchRepos(search || undefined)}
              >
                <RefreshCw className="mr-1 h-4 w-4" />
                다시 시도
              </Button>
            </div>
          )}

          {/* Empty */}
          {!loading && !error && repos.length === 0 && (
            <div className="flex flex-col items-center gap-2 rounded-lg border border-border p-8 text-center">
              <Search className="h-8 w-8 text-muted-foreground" />
              <p className="text-sm font-medium">접근 가능한 저장소가 없습니다</p>
              <p className="text-xs text-muted-foreground">
                GitHub App 설치 설정을 확인하거나 직접 입력 모드를 사용하세요.
              </p>
            </div>
          )}

          {/* Repo list */}
          {!loading && !error && repos.length > 0 && (
            <div className="space-y-2">
              {repos.map(repo => {
                const isSelected = value === repo.html_url
                return (
                  <button
                    key={repo.id}
                    type="button"
                    onClick={() =>
                      onChange(repo.html_url, repo.default_branch)
                    }
                    className={cn(
                      'flex w-full items-center gap-4 rounded-lg border-2 p-4 text-left transition-colors hover:bg-accent/50',
                      isSelected
                        ? 'border-primary bg-primary/5'
                        : 'border-border',
                    )}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <span className="truncate font-medium">
                          {repo.full_name}
                        </span>
                        <Badge
                          variant={repo.private ? 'secondary' : 'outline'}
                          className="shrink-0"
                        >
                          {repo.private ? (
                            <>
                              <Lock className="mr-1 h-3 w-3" />
                              Private
                            </>
                          ) : (
                            <>
                              <Globe className="mr-1 h-3 w-3" />
                              Public
                            </>
                          )}
                        </Badge>
                      </div>
                      {repo.description && (
                        <p className="mt-1 truncate text-sm text-muted-foreground">
                          {repo.description}
                        </p>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-1 text-xs text-muted-foreground">
                      <GitBranch className="h-3 w-3" />
                      {repo.default_branch}
                    </div>
                  </button>
                )
              })}
            </div>
          )}
        </>
      )}
    </div>
  )
}
