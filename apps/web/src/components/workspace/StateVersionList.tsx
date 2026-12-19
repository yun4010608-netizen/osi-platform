import { Link } from 'react-router-dom'
import { Download } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { formatRelativeTime } from '@/lib/format'
import { cn } from '@/lib/utils'
import type { StateVersion } from '@/types'

interface StateVersionListProps {
  versions: StateVersion[]
  selectedVersionId: string | null
  compareVersionId: string | null
  onSelectVersion: (versionId: string) => void
  onToggleCompare: (versionId: string) => void
  onDownload: (versionId: string) => void
  loading: boolean
}

/** 절대 시간 포맷 (툴팁용) — timezone 없는 UTC 문자열 보정 */
function formatAbsoluteTime(dateStr: string): string {
  const normalized = dateStr.endsWith('Z') || /[+-]\d{2}:\d{2}$/.test(dateStr)
    ? dateStr
    : dateStr + 'Z'
  return new Date(normalized).toLocaleString()
}

/**
 * State 버전 목록 (최신이 위). 줄을 누르면 그 버전을 보고, 체크하면 보고 있는 버전과 비교한다.
 * 보고 있는 버전은 B, 비교 대상은 A 로 표시한다.
 */
export function StateVersionList({
  versions,
  selectedVersionId,
  compareVersionId,
  onSelectVersion,
  onToggleCompare,
  onDownload,
  loading,
}: StateVersionListProps) {
  if (loading) {
    return (
      <div className="space-y-2 px-5 pb-4" data-testid="state-version-skeleton">
        {Array.from({ length: 4 }).map((_, i) => (
          <Skeleton key={i} className="h-12 w-full" />
        ))}
      </div>
    )
  }

  if (versions.length === 0) {
    return (
      <div className="flex items-center justify-center py-12 text-sm text-muted-foreground">
        아직 Apply된 State가 없습니다.
      </div>
    )
  }

  return (
    <div>
      {versions.map((version, index) => {
        const isSelected = version.id === selectedVersionId
        const isCompare = version.id === compareVersionId
        const marker = isSelected ? 'B' : isCompare ? 'A' : null

        return (
          <div
            key={version.id}
            role="button"
            tabIndex={0}
            aria-current={isSelected ? 'true' : undefined}
            data-testid={`state-version-${version.id}`}
            className={cn(
              'flex cursor-pointer items-center gap-3 border-t border-line-soft px-5 py-3 text-[13px] transition-colors dark:border-border',
              isSelected ? 'bg-muted shadow-[inset_3px_0_0_hsl(var(--foreground))]' : isCompare ? 'bg-muted/50' : 'hover:bg-muted/60',
            )}
            onClick={() => onSelectVersion(version.id)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault()
                onSelectVersion(version.id)
              }
            }}
          >
            {/* 비교 선택 */}
            <div onClick={(e) => e.stopPropagation()} className="flex flex-none items-center">
              <input
                type="checkbox"
                aria-label={`v${version.version_number} 비교 선택`}
                checked={isSelected || isCompare}
                onChange={() => onToggleCompare(version.id)}
                className="h-4 w-4 rounded accent-[hsl(var(--foreground))]"
              />
            </div>
            <span
              aria-hidden="true"
              className={cn(
                'flex h-6 w-6 flex-none items-center justify-center rounded-md font-mono text-xs font-bold',
                marker === 'B' && 'bg-foreground text-background',
                marker === 'A' && 'border-[1.5px] border-foreground',
                !marker && 'border border-dashed border-input',
              )}
            >
              {marker}
            </span>

            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="flex items-center gap-2">
                <span className="font-mono font-semibold">
                  {version.serial != null ? `serial ${version.serial}` : 'serial —'}
                </span>
                {index === 0 && (
                  <span className="rounded bg-success-bg px-1.5 text-xs font-semibold text-success">현재</span>
                )}
              </span>
              <span className="flex flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
                <span>v{version.version_number}</span>
                <span aria-hidden="true">·</span>
                {version.run_id ? (
                  <Link
                    to={`/runs/${version.run_id}`}
                    className="font-mono text-[#1E47C2] hover:text-foreground dark:text-info"
                    onClick={(e) => e.stopPropagation()}
                  >
                    {version.run_id.slice(0, 8)}
                  </Link>
                ) : (
                  <span>Run 없음</span>
                )}
                <span aria-hidden="true">·</span>
                <span title={formatAbsoluteTime(version.created_at)}>{formatRelativeTime(version.created_at)}</span>
              </span>
            </span>

            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8 flex-none"
              aria-label={`v${version.version_number} 다운로드`}
              onClick={(e) => {
                e.stopPropagation()
                onDownload(version.id)
              }}
            >
              <Download className="h-4 w-4" />
            </Button>
          </div>
        )
      })}
    </div>
  )
}
