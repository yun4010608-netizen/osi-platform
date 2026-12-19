import { useEffect, useMemo, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { AlertCircle, Lock, Search } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { PageHeader } from '@/components/osi/PageHeader'
import { FilterChip } from '@/components/osi/FilterChip'
import { CreateWorkspaceButton } from '@/components/workspace/CreateWorkspaceButton'
import { WorkspaceTable } from '@/components/workspace/WorkspaceTable'
import { useWorkspaces } from '@/hooks/useWorkspaces'
import { useProjects, useProject } from '@/hooks/useProjects'
import { RUN_STATUS_META, TONE_CLASSES } from '@/lib/run-status'
import type { Workspace, RunStatus } from '@/types'

type StatusFilter = RunStatus | 'idle' | 'all' | 'locked'

const STATUS_FILTERS: StatusFilter[] = ['all', 'needs_confirmation', 'running', 'policy_blocked', 'failed', 'locked', 'completed', 'idle']

function filterLabel(key: StatusFilter): string {
  if (key === 'all') return '전체'
  if (key === 'idle') return '미실행'
  if (key === 'locked') return '잠김'
  return RUN_STATUS_META[key].label
}

type SortKey = 'recent' | 'name'

const PAGE_SIZE = 20

function sortWorkspaces(list: Workspace[], sort: SortKey): Workspace[] {
  if (sort === 'name') return [...list].sort((a, b) => a.name.localeCompare(b.name))
  const time = (ws: Workspace) => new Date(ws.updated_at || ws.created_at).getTime()
  return [...list].sort((a, b) => time(b) - time(a))
}

const fieldClass =
  'flex h-10 items-center gap-2 rounded-lg border border-input bg-card pl-3 pr-1 text-[13px] text-muted-foreground'

export default function WorkspacesPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const projectId = searchParams.get('project') || undefined
  const query = searchParams.get('q') ?? ''
  const { project } = useProject(projectId)
  const { projects } = useProjects()

  // 입력값은 바로 반영하고, URL(q) 은 300ms 뒤에 바꾼다. 머리 검색창이 q 를 바꾸면 입력값도 따라간다.
  const [input, setInput] = useState(query)
  const [syncedQuery, setSyncedQuery] = useState(query)
  if (query !== syncedQuery) {
    setSyncedQuery(query)
    setInput(query)
  }
  // ?status= 로 들어오면 그 상태로 거른 채 연다 (개요의 지표 카드에서 온다)
  const [statusFilter, setStatusFilter] = useState<StatusFilter>(() => {
    const initial = searchParams.get('status') as StatusFilter | null
    return initial && STATUS_FILTERS.includes(initial) ? initial : 'all'
  })
  const [sort, setSort] = useState<SortKey>('recent')
  const [page, setPage] = useState(1)
  const [pageKey, setPageKey] = useState(`${projectId}|${query}|${statusFilter}`)
  const filterKey = `${projectId}|${query}|${statusFilter}`
  if (filterKey !== pageKey) {
    setPageKey(filterKey)
    setPage(1)
  }

  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  useEffect(() => () => { if (timer.current) clearTimeout(timer.current) }, [])

  function updateParams(changes: Record<string, string | undefined>) {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        for (const [key, value] of Object.entries(changes)) {
          if (value) next.set(key, value)
          else next.delete(key)
        }
        return next
      },
      { replace: true },
    )
  }

  function handleSearchChange(value: string) {
    setInput(value)
    if (timer.current) clearTimeout(timer.current)
    timer.current = setTimeout(() => updateParams({ q: value.trim() || undefined }), 300)
  }

  const { workspaces, total, totalPages, statusCounts, loading, error } = useWorkspaces({
    projectId,
    name: query || undefined,
    status: statusFilter !== 'all' && statusFilter !== 'locked' ? statusFilter : undefined,
    locked: statusFilter === 'locked',
    page,
  })
  // 잠김 칩은 잠금 서비스가 개수를 알려 줄 때만 (닿지 못하면 서버가 locked 를 빼고 보낸다)
  const filters = STATUS_FILTERS.filter((key) => key !== 'locked' || 'locked' in statusCounts || statusFilter === 'locked')

  const rows = useMemo(() => sortWorkspaces(workspaces, sort), [workspaces, sort])
  const projectOptions = useMemo(() => {
    if (project && !projects.some((p) => p.id === project.id)) return [...projects, project]
    return projects
  }, [projects, project])

  const filtered = query !== '' || statusFilter !== 'all' || !!projectId
  const from = total === 0 ? 0 : (page - 1) * PAGE_SIZE + 1
  const to = Math.min(page * PAGE_SIZE, total)

  return (
    <div className="flex flex-col gap-5">
      <PageHeader
        title="워크스페이스"
        description={`${loading && total === 0 ? '…' : `${total}개`} 워크스페이스 · 접근 권한이 있는 항목만 표시됩니다`}
        actions={<CreateWorkspaceButton projectId={projectId} />}
      />

      <div className="flex flex-wrap items-center gap-2.5">
        <label className="flex h-10 flex-[1_1_260px] items-center gap-2 rounded-lg border border-input bg-card px-3 text-muted-foreground">
          <Search className="h-4 w-4" strokeWidth={1.8} aria-hidden="true" />
          <input
            type="search"
            aria-label="이름으로 필터"
            placeholder="이름으로 필터"
            value={input}
            onChange={(e) => handleSearchChange(e.target.value)}
            className="min-w-0 flex-1 border-0 bg-transparent text-[13px] text-foreground outline-none placeholder:text-muted-foreground"
          />
        </label>
        <label className={fieldClass}>
          프로젝트
          <select
            value={projectId ?? ''}
            onChange={(e) => updateParams({ project: e.target.value || undefined })}
            className="h-9 border-0 bg-transparent pr-1 text-foreground outline-none"
          >
            <option value="">전체</option>
            {projectOptions.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </label>
        <label className={fieldClass}>
          정렬
          <select
            value={sort}
            onChange={(e) => setSort(e.target.value as SortKey)}
            className="h-9 border-0 bg-transparent pr-1 text-foreground outline-none"
          >
            <option value="recent">최근 활동순</option>
            <option value="name">이름순</option>
          </select>
        </label>
      </div>

      <div role="group" aria-label="상태 필터" className="flex flex-wrap gap-1.5">
        {filters.map((key) => (
          <FilterChip
            key={key}
            pressed={statusFilter === key}
            onClick={() => setStatusFilter(key)}
            dotClassName={
              key === 'all' || key === 'idle' || key === 'locked' ? undefined : TONE_CLASSES[RUN_STATUS_META[key].tone].dot
            }
            icon={key === 'locked' ? <Lock aria-hidden="true" className="h-3 w-3" strokeWidth={2.2} /> : undefined}
            count={statusCounts[key] ?? (Object.keys(statusCounts).length > 0 ? 0 : undefined)}
          >
            {filterLabel(key)}
          </FilterChip>
        ))}
      </div>

      {error ? (
        <div className="flex flex-col items-center justify-center gap-2 rounded-card border bg-card p-12 text-muted-foreground">
          <AlertCircle className="h-8 w-8" />
          <p className="text-sm">{error}</p>
        </div>
      ) : (
        <section aria-label="워크스페이스 목록" className="overflow-hidden rounded-card border bg-card">
          <WorkspaceTable
            workspaces={rows}
            loading={loading}
            emptyText={filtered ? '조건에 맞는 워크스페이스가 없습니다.' : '워크스페이스가 없습니다.'}
          />
          {total > 0 && (
            <div className="flex flex-wrap items-center justify-between gap-2.5 border-t border-line-soft px-5 py-3 text-[13px] text-muted-foreground dark:border-border">
              <span>
                {from}–{to} / {total}
              </span>
              <div className="flex gap-1.5">
                <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => setPage((p) => p - 1)}>
                  이전
                </Button>
                <Button variant="outline" size="sm" disabled={page >= totalPages} onClick={() => setPage((p) => p + 1)}>
                  다음
                </Button>
              </div>
            </div>
          )}
        </section>
      )}
    </div>
  )
}
