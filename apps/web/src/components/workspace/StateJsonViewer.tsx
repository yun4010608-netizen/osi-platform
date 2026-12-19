import { useState, useMemo, useCallback } from 'react'
import { Search, ChevronRight, ChevronDown, FileJson } from 'lucide-react'
import { Skeleton } from '@/components/ui/skeleton'

interface StateJsonViewerProps {
  content: Record<string, unknown> | null
  loading: boolean
  versionLabel: string
}

/* ------------------------------------------------------------------ */
/*  Recursive JSON tree renderer with collapse/expand & search        */
/* ------------------------------------------------------------------ */

interface JsonNodeProps {
  keyName?: string
  value: unknown
  depth: number
  defaultExpandDepth: number
  searchTerm: string
}

/** Check whether a value (or any nested child) contains the search term */
function matchesSearch(value: unknown, term: string): boolean {
  if (!term) return true
  const lower = term.toLowerCase()

  if (value === null || value === undefined) {
    return String(value).toLowerCase().includes(lower)
  }
  if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') {
    return String(value).toLowerCase().includes(lower)
  }
  if (Array.isArray(value)) {
    return value.some((v) => matchesSearch(v, term))
  }
  if (typeof value === 'object') {
    return Object.entries(value as Record<string, unknown>).some(
      ([k, v]) => k.toLowerCase().includes(lower) || matchesSearch(v, term),
    )
  }
  return false
}

function JsonNode({ keyName, value, depth, defaultExpandDepth, searchTerm }: JsonNodeProps) {
  const [expanded, setExpanded] = useState(depth < defaultExpandDepth)

  const isObject = value !== null && typeof value === 'object' && !Array.isArray(value)
  const isArray = Array.isArray(value)
  const isExpandable = isObject || isArray

  const toggle = useCallback(() => setExpanded((prev) => !prev), [])

  /* ---- leaf value rendering ---- */
  if (!isExpandable) {
    const rendered = renderPrimitive(value)
    return (
      <div className="flex" style={{ paddingLeft: depth * 16 }}>
        {keyName !== undefined && (
          <span className="text-violet-600 dark:text-violet-400">"{keyName}"</span>
        )}
        {keyName !== undefined && <span className="text-muted-foreground mr-1">: </span>}
        {rendered}
      </div>
    )
  }

  /* ---- expandable (object / array) ---- */
  const entries = isArray
    ? (value as unknown[]).map((v, i) => [String(i), v] as const)
    : Object.entries(value as Record<string, unknown>)

  const filteredEntries = searchTerm
    ? entries.filter(([k, v]) =>
        k.toLowerCase().includes(searchTerm.toLowerCase()) || matchesSearch(v, searchTerm),
      )
    : entries

  const bracketOpen = isArray ? '[' : '{'
  const bracketClose = isArray ? ']' : '}'
  const childCount = entries.length

  return (
    <div>
      {/* header row */}
      <div
        className="flex items-center cursor-pointer hover:bg-muted/50 rounded"
        style={{ paddingLeft: depth * 16 }}
        onClick={toggle}
        role="button"
        tabIndex={0}
        aria-expanded={expanded}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault()
            toggle()
          }
        }}
      >
        {expanded ? (
          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
        ) : (
          <ChevronRight className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
        )}
        {keyName !== undefined && (
          <span className="text-violet-600 dark:text-violet-400 ml-0.5">"{keyName}"</span>
        )}
        {keyName !== undefined && <span className="text-muted-foreground mr-1">: </span>}
        <span className="text-muted-foreground">
          {bracketOpen}
          {!expanded && (
            <span className="text-xs ml-1 mr-1">
              {childCount} {childCount === 1 ? 'item' : 'items'}
            </span>
          )}
          {!expanded && bracketClose}
        </span>
      </div>

      {/* children */}
      {expanded && (
        <>
          {filteredEntries.map(([k, v], idx) => (
            <div key={k}>
              <JsonNode
                keyName={isArray ? undefined : k}
                value={v}
                depth={depth + 1}
                defaultExpandDepth={defaultExpandDepth}
                searchTerm={searchTerm}
              />
              {idx < filteredEntries.length - 1 && (
                <span
                  className="text-muted-foreground"
                  style={{ paddingLeft: (depth + 1) * 16 }}
                >
                  ,
                </span>
              )}
            </div>
          ))}
          <div className="text-muted-foreground" style={{ paddingLeft: depth * 16 }}>
            {bracketClose}
          </div>
        </>
      )}
    </div>
  )
}

function renderPrimitive(value: unknown) {
  if (value === null) {
    return <span className="text-orange-500 dark:text-orange-400">null</span>
  }
  if (typeof value === 'boolean') {
    return <span className="text-blue-600 dark:text-blue-400">{String(value)}</span>
  }
  if (typeof value === 'number') {
    return <span className="text-green-600 dark:text-green-400">{value}</span>
  }
  // string
  return <span className="text-amber-700 dark:text-amber-400">"{String(value)}"</span>
}

/* ------------------------------------------------------------------ */
/*  Main component                                                     */
/* ------------------------------------------------------------------ */

/** State JSON 뷰어 – 구문 강조, 트리 접기/펼치기, 검색 기능 (읽기 전용) */
export function StateJsonViewer({ content, loading, versionLabel }: StateJsonViewerProps) {
  const [searchTerm, setSearchTerm] = useState('')

  const hasContent = content !== null && content !== undefined

  /* Memoize the tree so it doesn't re-render on every keystroke unless content changes */
  const tree = useMemo(() => {
    if (!hasContent) return null
    return (
      <JsonNode
        value={content}
        depth={0}
        defaultExpandDepth={Infinity}
        searchTerm={searchTerm}
      />
    )
  }, [content, hasContent, searchTerm])

  /* ---- Loading skeleton ---- */
  if (loading) {
    return (
      <div className="flex flex-col gap-3 p-4" data-testid="state-json-skeleton">
        <Skeleton className="h-6 w-40" />
        <Skeleton className="h-8 w-full" />
        <div className="space-y-2 mt-2">
          {Array.from({ length: 8 }).map((_, i) => (
            <Skeleton key={i} className="h-4" style={{ width: `${80 - i * 5}%` }} />
          ))}
        </div>
      </div>
    )
  }

  /* ---- Empty / no selection ---- */
  if (!hasContent) {
    return (
      <div className="flex flex-col items-center justify-center gap-3 py-16 text-muted-foreground">
        <FileJson className="h-8 w-8" />
        <p className="text-sm">버전을 선택하세요</p>
      </div>
    )
  }

  /* ---- JSON viewer ---- */
  return (
    <div className="flex flex-col h-full">
      {/* Header: version label + search */}
      <div className="flex items-center justify-between gap-3 border-b px-4 py-2">
        <h3 className="text-sm font-medium truncate">{versionLabel}</h3>
        <div className="relative w-56">
          <Search className="absolute left-2 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-muted-foreground" />
          <input
            type="text"
            placeholder="JSON 검색..."
            value={searchTerm}
            onChange={(e) => setSearchTerm(e.target.value)}
            className="w-full rounded-md border bg-background py-1.5 pl-7 pr-3 text-xs placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            aria-label="JSON 검색"
          />
        </div>
      </div>

      {/* Tree */}
      <div
        className="flex-1 overflow-auto p-4 font-mono text-xs leading-relaxed select-text"
        data-testid="state-json-tree"
      >
        {tree}
      </div>
    </div>
  )
}
