import { useState, useMemo } from 'react'
import { ChevronDown, ChevronRight, Search } from 'lucide-react'
import { Input } from '@/components/ui/input'
import type { StateResource } from '@/types'

interface StateResourceListProps {
  resources: StateResource[]
  selected: Set<string>
  onSelectionChange: (selected: Set<string>) => void
}

/** State 리소스 목록 (타입별 그룹핑, 검색, 체크박스 다중 선택) */
export function StateResourceList({ resources, selected, onSelectionChange }: StateResourceListProps) {
  const [search, setSearch] = useState('')
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set())

  const filtered = useMemo(() => {
    if (!search.trim()) return resources
    const q = search.toLowerCase()
    return resources.filter(r =>
      r.address.toLowerCase().includes(q) ||
      r.type.toLowerCase().includes(q) ||
      r.name.toLowerCase().includes(q)
    )
  }, [resources, search])

  const grouped = useMemo(() => {
    const map = new Map<string, StateResource[]>()
    for (const r of filtered) {
      const group = r.type
      if (!map.has(group)) map.set(group, [])
      map.get(group)!.push(r)
    }
    return map
  }, [filtered])

  const toggleCollapse = (type: string) => {
    setCollapsed(prev => {
      const next = new Set(prev)
      if (next.has(type)) next.delete(type)
      else next.add(type)
      return next
    })
  }

  const toggleResource = (address: string) => {
    const next = new Set(selected)
    if (next.has(address)) next.delete(address)
    else next.add(address)
    onSelectionChange(next)
  }

  const toggleGroup = (type: string) => {
    const groupResources = grouped.get(type) ?? []
    const allSelected = groupResources.every(r => selected.has(r.address))
    const next = new Set(selected)
    for (const r of groupResources) {
      if (allSelected) next.delete(r.address)
      else next.add(r.address)
    }
    onSelectionChange(next)
  }

  if (resources.length === 0) {
    return (
      <div className="flex items-center justify-center py-8 text-sm text-muted-foreground">
        현재 관리 중인 리소스가 없습니다
      </div>
    )
  }

  return (
    <div className="space-y-3">
      <div className="relative">
        <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          placeholder="리소스 검색..."
          value={search}
          onChange={e => setSearch(e.target.value)}
          className="pl-9"
        />
      </div>

      {filtered.length === 0 ? (
        <p className="py-4 text-center text-sm text-muted-foreground">검색 결과가 없습니다.</p>
      ) : (
        <div className="max-h-80 overflow-y-auto rounded-md border">
          {Array.from(grouped.entries()).map(([type, items]) => {
            const isCollapsed = collapsed.has(type)
            const allSelected = items.every(r => selected.has(r.address))
            const someSelected = items.some(r => selected.has(r.address))

            return (
              <div key={type}>
                <div
                  className="flex items-center gap-2 border-b bg-muted/30 px-3 py-2 text-sm font-medium cursor-pointer hover:bg-muted/50"
                  role="button"
                  tabIndex={0}
                  onClick={() => toggleCollapse(type)}
                  onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); toggleCollapse(type) } }}
                >
                  <input
                    type="checkbox"
                    checked={allSelected}
                    ref={el => { if (el) el.indeterminate = someSelected && !allSelected }}
                    onChange={e => { e.stopPropagation(); toggleGroup(type) }}
                    onClick={e => e.stopPropagation()}
                    className="accent-primary"
                  />
                  {isCollapsed ? <ChevronRight className="h-4 w-4" /> : <ChevronDown className="h-4 w-4" />}
                  <span>{type}</span>
                  <span className="text-xs text-muted-foreground">({items.length})</span>
                </div>
                {!isCollapsed && items.map(r => (
                  <label
                    key={r.address}
                    className="flex items-center gap-2 border-b px-6 py-2 text-sm cursor-pointer hover:bg-muted/20 last:border-0"
                  >
                    <input
                      type="checkbox"
                      checked={selected.has(r.address)}
                      onChange={() => toggleResource(r.address)}
                      className="accent-primary"
                    />
                    <span className="font-mono text-xs">{r.address}</span>
                  </label>
                ))}
              </div>
            )
          })}
        </div>
      )}

      <p className="text-xs text-muted-foreground">
        {selected.size}개 리소스 선택됨
      </p>
    </div>
  )
}
