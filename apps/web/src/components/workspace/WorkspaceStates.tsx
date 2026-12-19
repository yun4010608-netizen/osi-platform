import { useCallback, useEffect, useState } from 'react'
import { AlertCircle, Database, Download, RefreshCw } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useStateVersions } from '@/hooks/useStateVersions'
import { stateApi } from '@/services/state-api'
import { cn } from '@/lib/utils'
import type { StateResource } from '@/types'
import { StateVersionList } from './StateVersionList'
import { StateJsonViewer } from './StateJsonViewer'
import { StateDiffViewer } from './StateDiffViewer'

type StateView = 'diff' | 'resources' | 'json'

interface WorkspaceStatesProps {
  workspaceId: string
}

/** 워크스페이스 상태(States) 탭 – 버전 목록 + JSON 뷰어 / diff 뷰어 */
export function WorkspaceStates({ workspaceId }: WorkspaceStatesProps) {
  const {
    versions,
    selectedVersion,
    loading,
    error,
    missing,
    fetchVersions,
    fetchVersionContent,
    downloadState,
    retry,
  } = useStateVersions()

  const [selectedVersionId, setSelectedVersionId] = useState<string | null>(null)
  const [compareVersionId, setCompareVersionId] = useState<string | null>(null)
  const [compareContent, setCompareContent] = useState<Record<string, unknown> | null>(null)
  const [contentLoading, setContentLoading] = useState(false)

  // Fetch version list on mount
  useEffect(() => {
    fetchVersions(workspaceId)
  }, [workspaceId, fetchVersions])

  // Auto-select latest version when versions load
  useEffect(() => {
    if (versions.length > 0 && selectedVersionId === null) {
      const latestId = versions[0].id
      setSelectedVersionId(latestId)
      fetchVersionContent(workspaceId, latestId)
    }
  }, [versions, selectedVersionId, workspaceId, fetchVersionContent])

  const handleSelectVersion = useCallback(
    (versionId: string) => {
      setSelectedVersionId(versionId)
      setCompareVersionId(null)
      setCompareContent(null)
      fetchVersionContent(workspaceId, versionId)
    },
    [workspaceId, fetchVersionContent],
  )

  const handleToggleCompare = useCallback(
    async (versionId: string) => {
      // If clicking the already-selected version, ignore
      if (versionId === selectedVersionId) return

      if (compareVersionId === versionId) {
        // Deselect compare
        setCompareVersionId(null)
        setCompareContent(null)
      } else {
        // Select for compare – fetch its content
        setCompareVersionId(versionId)
        setContentLoading(true)
        try {
          const { data } = await (await import('@/services/workspace-api')).workspaceApi.getStateVersion(
            workspaceId,
            versionId,
          )
          const raw = data as unknown as Record<string, unknown>
          let stateObj: Record<string, unknown> = {}
          if (typeof raw.data === 'string') {
            try { stateObj = JSON.parse(raw.data) } catch { stateObj = {} }
          } else if (raw.data && typeof raw.data === 'object') {
            stateObj = raw.data as Record<string, unknown>
          } else if (raw.state && typeof raw.state === 'object') {
            stateObj = raw.state as Record<string, unknown>
          }
          setCompareContent(stateObj)
        } catch {
          setCompareContent(null)
        } finally {
          setContentLoading(false)
        }
      }
    },
    [workspaceId, selectedVersionId, compareVersionId],
  )

  const handleDownload = useCallback(
    (versionId: string) => {
      downloadState(workspaceId, versionId)
    },
    [workspaceId, downloadState],
  )

  // Helper to build version label
  const versionLabel = (id: string | null) => {
    if (!id) return ''
    const v = versions.find((ver) => ver.id === id)
    if (!v) return id
    return v.serial != null ? `serial ${v.serial} · v${v.version_number}` : `v${v.version_number}`
  }

  const isCompareMode = compareVersionId !== null && compareContent !== null

  // 보기: 비교 대상을 고르면 Diff 로 넘어간다 (직접 고른 보기가 있으면 그것을 따른다)
  const [chosenView, setChosenView] = useState<StateView | null>(null)
  const view: StateView = chosenView === 'diff' && !isCompareMode ? 'json' : chosenView ?? (isCompareMode ? 'diff' : 'json')

  // 현재 State 의 리소스 (리소스 탭)
  const [resources, setResources] = useState<StateResource[] | null>(null)
  useEffect(() => {
    let cancelled = false
    stateApi
      .listResources(workspaceId)
      .then(({ data }) => { if (!cancelled) setResources(data.resources ?? []) })
      .catch(() => { if (!cancelled) setResources(null) })
    return () => { cancelled = true }
  }, [workspaceId])

  // Diff 는 오래된 버전을 왼쪽, 새 버전을 오른쪽에 둔다
  const selectedMeta = versions.find((v) => v.id === selectedVersionId)
  const compareMeta = versions.find((v) => v.id === compareVersionId)
  const compareIsOlder = (compareMeta?.serial ?? 0) <= (selectedMeta?.serial ?? 0)

  /* ---- Error state ---- */
  if (error && versions.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center gap-3 py-16 text-muted-foreground">
        <AlertCircle className="h-8 w-8 text-destructive" />
        <p className="text-sm">{error}</p>
        <Button variant="outline" size="sm" onClick={retry}>
          <RefreshCw className="mr-2 h-4 w-4" />
          재시도
        </Button>
      </div>
    )
  }

  /* ---- Loading skeleton (initial load, no versions yet) ---- */
  if (loading && versions.length === 0) {
    return (
      <div className="flex gap-4 p-4" data-testid="workspace-states-skeleton">
        {/* Left panel skeleton */}
        <div className="w-1/3 space-y-2">
          {Array.from({ length: 5 }).map((_, i) => (
            <Skeleton key={i} className="h-10 w-full" />
          ))}
        </div>
        {/* Right panel skeleton */}
        <div className="flex-1 space-y-2">
          <Skeleton className="h-6 w-40" />
          <Skeleton className="h-8 w-full" />
          {Array.from({ length: 6 }).map((_, i) => (
            <Skeleton key={i} className="h-4" style={{ width: `${85 - i * 6}%` }} />
          ))}
        </div>
      </div>
    )
  }

  /* ---- Empty state ---- */
  if (!loading && versions.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center gap-3 py-16 text-muted-foreground">
        <Database className="h-8 w-8" />
        <p className="text-sm">이 워크스페이스에 저장된 State가 없습니다.</p>
      </div>
    )
  }

  const tabs: { key: StateView; label: string; disabled?: boolean }[] = [
    { key: 'diff', label: 'Diff', disabled: !isCompareMode },
    { key: 'resources', label: resources ? `리소스 ${resources.length}` : '리소스' },
    { key: 'json', label: 'JSON' },
  ]

  /* ---- Main layout: 버전 목록 + 보기(Diff · 리소스 · JSON) ---- */
  return (
    <div className="flex flex-wrap items-start gap-5">
      <section aria-labelledby="st-versions" className="min-w-0 flex-[1_1_340px] overflow-hidden rounded-card border bg-card">
        <div className="flex flex-col gap-0.5 px-5 py-4">
          <h2 id="st-versions" className="text-base font-semibold">State 버전</h2>
          <p className="text-[13px] text-muted-foreground">줄을 눌러 보고, 다른 버전을 체크하면 비교합니다</p>
        </div>
        <StateVersionList
          versions={versions}
          selectedVersionId={selectedVersionId}
          compareVersionId={compareVersionId}
          onSelectVersion={handleSelectVersion}
          onToggleCompare={handleToggleCompare}
          onDownload={handleDownload}
          loading={loading}
        />
      </section>

      <section aria-label="State 내용" className="min-w-0 flex-[2_1_560px] overflow-hidden rounded-card border bg-card">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b px-5 py-3">
          <div role="tablist" aria-label="State 보기" className="inline-flex gap-0.5 rounded-[9px] bg-secondary p-[3px]">
            {tabs.map((tab) => (
              <button
                key={tab.key}
                type="button"
                role="tab"
                aria-selected={view === tab.key}
                disabled={tab.disabled}
                title={tab.disabled ? '왼쪽에서 비교할 버전을 체크하세요' : undefined}
                onClick={() => setChosenView(tab.key)}
                className={cn(
                  'h-8 rounded-[7px] px-3.5 text-[13px] disabled:cursor-not-allowed disabled:opacity-50',
                  view === tab.key ? 'bg-card font-semibold shadow-sm' : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {tab.label}
              </button>
            ))}
          </div>
          {selectedVersionId && (
            <Button size="sm" onClick={() => handleDownload(selectedVersionId)}>
              <Download className="h-4 w-4" />
              {selectedMeta?.serial != null ? `serial ${selectedMeta.serial} 다운로드` : '다운로드'}
            </Button>
          )}
        </div>

        <div role="tabpanel" aria-label={tabs.find((t) => t.key === view)?.label} className="max-h-[70vh] overflow-auto">
          {view === 'diff' && isCompareMode && selectedVersion && compareContent && (
            <StateDiffViewer
              oldContent={compareIsOlder ? compareContent : selectedVersion.state}
              newContent={compareIsOlder ? selectedVersion.state : compareContent}
              oldVersionLabel={`${compareIsOlder ? 'A' : 'B'} · ${versionLabel(compareIsOlder ? compareVersionId : selectedVersionId)}`}
              newVersionLabel={`${compareIsOlder ? 'B' : 'A'} · ${versionLabel(compareIsOlder ? selectedVersionId : compareVersionId)}`}
            />
          )}
          {view === 'resources' && (
            resources === null ? (
              <p className="px-5 py-8 text-center text-sm text-muted-foreground">리소스 목록을 불러오지 못했습니다.</p>
            ) : resources.length === 0 ? (
              <p className="px-5 py-8 text-center text-sm text-muted-foreground">현재 State 에 리소스가 없습니다.</p>
            ) : (
              <table className="w-full border-collapse text-[13px]">
                <thead>
                  <tr className="bg-muted text-left text-xs text-muted-foreground">
                    <th scope="col" className="px-5 py-2.5 font-medium">주소</th>
                    <th scope="col" className="px-3 py-2.5 font-medium">타입</th>
                    <th scope="col" className="px-5 py-2.5 font-medium">프로바이더</th>
                  </tr>
                </thead>
                <tbody>
                  {resources.map((r) => (
                    <tr key={r.address} className="border-t border-line-soft dark:border-border">
                      <td className="break-all px-5 py-2.5 font-mono">{r.address}</td>
                      <td className="px-3 py-2.5 font-mono text-ink-2 dark:text-muted-foreground">{r.type}</td>
                      <td className="px-5 py-2.5 text-muted-foreground">{r.provider.replace(/^provider\["(?:[^/"]+\/)?([^"]+)"\]$/, '$1')}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )
          )}
          {view === 'json' && (
            missing ? (
              <p className="px-5 py-10 text-center text-sm text-muted-foreground">
                이 버전의 State 파일이 아직 없습니다. Apply 가 State 를 쓰고 나면 보입니다.
              </p>
            ) : (
              <StateJsonViewer
                content={selectedVersion?.state ?? null}
                loading={contentLoading || (loading && selectedVersion === null)}
                versionLabel={versionLabel(selectedVersionId)}
              />
            )
          )}
        </div>
        <p className="border-t px-5 py-2.5 text-xs text-muted-foreground">
          리소스 탭은 현재 State 기준입니다. 고른 버전의 리소스는 JSON 에서 보세요.
        </p>
      </section>
    </div>
  )
}
