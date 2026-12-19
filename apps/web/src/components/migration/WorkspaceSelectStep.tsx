import { useState, useEffect, useCallback, useMemo } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { MigrationStep } from './MigrationStep'
import { Search } from 'lucide-react'
import { migrationApi } from '@/services/migration-api'
import type { TFCWorkspace } from '@/types/migration'

const PAGE_SIZE_OPTIONS = [20, 50, 100] as const

interface WorkspaceSelectStepProps {
  apiKey: string
  projectId: string
  organization: string
  workspaces: TFCWorkspace[]
  selectedIds: string[]
  onWorkspacesLoaded: (workspaces: TFCWorkspace[]) => void
  onToggle: (id: string) => void
  onToggleAll: () => void
  onNext: () => void
}

export function WorkspaceSelectStep({
  apiKey,
  projectId,
  organization,
  workspaces,
  selectedIds,
  onWorkspacesLoaded,
  onToggle,
  onToggleAll,
  onNext,
}: WorkspaceSelectStepProps) {
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [fetched, setFetched] = useState(false)
  const [search, setSearch] = useState('')
  const [pageSize, setPageSize] = useState<number>(100)
  const [pageNumber, setPageNumber] = useState(1)
  const [allLoaded, setAllLoaded] = useState(false)

  const fetchWorkspaces = useCallback(async (opts?: { all?: boolean; page?: number; size?: number }) => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await migrationApi.listWorkspaces(apiKey, projectId, organization, {
        all: opts?.all,
        page_size: opts?.size ?? pageSize,
        page_number: opts?.page ?? pageNumber,
      })
      onWorkspacesLoaded(data.workspaces)
      if (opts?.all || !data.pagination) {
        setAllLoaded(true)
      }
    } catch {
      setError('워크스페이스 목록을 불러올 수 없습니다.')
    } finally {
      setLoading(false)
      setFetched(true)
    }
  }, [apiKey, projectId, organization, pageSize, pageNumber, onWorkspacesLoaded])

  useEffect(() => {
    if (!fetched && workspaces.length === 0) {
      fetchWorkspaces()
    }
  }, [fetchWorkspaces, fetched, workspaces.length])

  const handlePageSizeChange = (newSize: number) => {
    setPageSize(newSize)
    setPageNumber(1)
    setAllLoaded(false)
    setFetched(false)
    fetchWorkspaces({ size: newSize, page: 1 })
  }

  const handlePageChange = (newPage: number) => {
    setPageNumber(newPage)
    fetchWorkspaces({ page: newPage })
  }

  const handleLoadAll = async () => {
    await fetchWorkspaces({ all: true })
  }

  const handleSelectAllAndLoad = async () => {
    if (!allLoaded) {
      await fetchWorkspaces({ all: true })
    }
    onToggleAll()
  }

  const filtered = useMemo(
    () =>
      search.trim()
        ? workspaces.filter(ws =>
            ws.name.toLowerCase().includes(search.trim().toLowerCase()),
          )
        : workspaces,
    [workspaces, search],
  )

  const allSelected = workspaces.length > 0 && selectedIds.length === workspaces.length

  return (
    <MigrationStep title="워크스페이스" description="옮길 워크스페이스를 고르세요.">
      <div className="space-y-4">
        {loading && <p className="text-sm text-muted-foreground">로딩 중...</p>}

        {error && (
          <div className="space-y-2">
            <div className="rounded-inner border border-danger-line bg-danger-bg p-3 text-sm text-danger" role="alert">
              {error}
            </div>
            <Button variant="outline" onClick={() => fetchWorkspaces()}>재시도</Button>
          </div>
        )}

        {!loading && !error && workspaces.length > 0 && (
          <>
            {/* 페이지 크기 선택 + 전체 로드 */}
            <div className="flex items-center gap-3 flex-wrap">
              <div className="flex items-center gap-2">
                <label htmlFor="page-size-select" className="text-sm text-muted-foreground whitespace-nowrap">
                  페이지 크기:
                </label>
                <select
                  id="page-size-select"
                  className="rounded-md border bg-background px-2 py-1 text-sm"
                  value={allLoaded ? 'all' : pageSize}
                  onChange={e => {
                    const val = e.target.value
                    if (val === 'all') {
                      handleLoadAll()
                    } else {
                      handlePageSizeChange(Number(val))
                    }
                  }}
                >
                  {PAGE_SIZE_OPTIONS.map(size => (
                    <option key={size} value={size}>{size}개</option>
                  ))}
                  <option value="all">전체</option>
                </select>
              </div>

              {!allLoaded && (
                <div className="flex items-center gap-2">
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={pageNumber <= 1}
                    onClick={() => handlePageChange(pageNumber - 1)}
                  >
                    이전
                  </Button>
                  <span className="text-sm text-muted-foreground">
                    {pageNumber} 페이지
                  </span>
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={workspaces.length < pageSize}
                    onClick={() => handlePageChange(pageNumber + 1)}
                  >
                    다음
                  </Button>
                </div>
              )}

              {allLoaded && (
                <span className="text-xs text-muted-foreground">
                  전체 {workspaces.length}개 로드됨
                </span>
              )}
            </div>

            <div className="relative">
              <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
              <Input
                placeholder="워크스페이스 검색..."
                value={search}
                onChange={e => setSearch(e.target.value)}
                className="pl-9"
              />
            </div>

            <div className="flex items-center gap-2 border-b pb-2">
              <input
                type="checkbox"
                id="select-all"
                checked={allSelected}
                onChange={handleSelectAllAndLoad}
                className="rounded"
                aria-label="전체 선택"
              />
              <label htmlFor="select-all" className="text-sm font-medium cursor-pointer">
                전체 선택 ({selectedIds.length}/{workspaces.length})
                {!allLoaded && (
                  <span className="text-xs text-muted-foreground ml-1">
                    (선택 시 모든 워크스페이스를 불러옵니다)
                  </span>
                )}
              </label>
              {search && (
                <span className="text-xs text-muted-foreground ml-auto">
                  검색 결과: {filtered.length}개
                </span>
              )}
            </div>

            <div className="max-h-[60vh] overflow-y-auto space-y-1">
              {filtered.map(ws => (
                <label
                  key={ws.id}
                  className={`flex items-center gap-3 p-2 rounded cursor-pointer hover:bg-muted/50 ${
                    selectedIds.includes(ws.id) ? 'bg-muted' : ''
                  }`}
                >
                  <input
                    type="checkbox"
                    checked={selectedIds.includes(ws.id)}
                    onChange={() => onToggle(ws.id)}
                    className="rounded"
                    aria-label={ws.name}
                  />
                  <div className="flex-1 min-w-0">
                    <div className="font-medium text-sm truncate">{ws.name}</div>
                    <div className="text-xs text-muted-foreground">
                      최종 업데이트: {new Date(ws.updated_at).toLocaleDateString()}
                    </div>
                  </div>
                  <Badge variant="outline" className="text-xs shrink-0">
                    v{ws.terraform_version}
                  </Badge>
                </label>
              ))}
              {filtered.length === 0 && search && (
                <p className="text-sm text-muted-foreground text-center py-4">
                  "{search}"에 해당하는 워크스페이스가 없습니다.
                </p>
              )}
            </div>
          </>
        )}

        <Button onClick={onNext} disabled={selectedIds.length === 0}>
          다음 ({selectedIds.length}개 선택)
        </Button>
      </div>
    </MigrationStep>
  )
}
