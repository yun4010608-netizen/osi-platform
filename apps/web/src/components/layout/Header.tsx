import { useEffect, useRef, useState, type FormEvent, type RefObject } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { Menu, Moon, Search, Sun } from 'lucide-react'
import { useTheme } from '@/hooks/useTheme'
import { Button } from '@/components/ui/button'
import { UserMenu } from './UserMenu'
import { useBreadcrumbs, type Crumb } from '@/contexts/BreadcrumbContext'
import { sectionCrumb } from '@/lib/breadcrumbs'
import { cn } from '@/lib/utils'

interface HeaderProps {
  orgName?: string
  onToggleSidebar: () => void
  /** 서랍을 닫으면 포커스를 돌려받는 메뉴 버튼 */
  menuButtonRef?: RefObject<HTMLButtonElement>
}

/** 상단 바 (높이 68): 경로 · 검색(⌘K) · 테마 · 사용자 메뉴 */
export function Header({ orgName, onToggleSidebar, menuButtonRef }: HeaderProps) {
  const { theme, toggleTheme } = useTheme()
  const location = useLocation()
  const navigate = useNavigate()
  const [query, setQuery] = useState('')
  const pageCrumbs = useBreadcrumbs()
  // 화면이 알린 경로가 있으면 그것, 없으면 주소로 구역 이름만
  const crumbs: Crumb[] = pageCrumbs ?? [sectionCrumb(location.pathname, location.search)]
  const searchRef = useRef<HTMLInputElement>(null)

  // ⌘K / Ctrl+K 로 검색창에 바로 간다
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        searchRef.current?.focus()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const onSearch = (event: FormEvent) => {
    event.preventDefault()
    const q = query.trim()
    navigate(q ? `/workspaces?q=${encodeURIComponent(q)}` : '/workspaces')
  }

  return (
    <header className="flex min-h-[68px] items-center gap-x-3 gap-y-3 border-b bg-card px-4 py-3.5 md:flex-wrap md:gap-x-4 md:px-8">
      <Button
        ref={menuButtonRef}
        variant="outline"
        size="icon"
        className="h-11 w-11 shrink-0 md:hidden"
        onClick={onToggleSidebar}
        aria-label="메뉴 열기"
      >
        <Menu className="h-4 w-4" />
      </Button>
      <nav aria-label="경로" className="flex min-w-0 flex-1 basis-[200px] items-center gap-2 text-[13px] text-muted-foreground">
        {orgName && (
          <>
            <span className="truncate">{orgName}</span>
            <span aria-hidden="true">/</span>
          </>
        )}
        {crumbs.map((crumb, i) => {
          const last = i === crumbs.length - 1
          return (
            <span key={`${i}-${crumb.label}`} className="flex min-w-0 items-center gap-2">
              {i > 0 && <span aria-hidden="true">/</span>}
              {last || !crumb.to ? (
                <span
                  aria-current={last ? 'page' : undefined}
                  className={cn('truncate', last && 'font-medium text-foreground', crumb.mono && 'font-mono text-xs')}
                >
                  {crumb.label}
                </span>
              ) : (
                <Link to={crumb.to} className={cn('truncate hover:text-foreground hover:underline', crumb.mono && 'font-mono text-xs')}>
                  {crumb.label}
                </Link>
              )}
            </span>
          )
        })}
      </nav>

      {/* 좁은 화면은 검색창 대신 워크스페이스 목록(이름 필터)으로 가는 버튼 하나 — 머리띠를 한 줄로 */}
      <Link
        to="/workspaces"
        aria-label="워크스페이스 검색"
        className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-md border border-input bg-card text-muted-foreground md:hidden"
      >
        <Search className="h-4 w-4" strokeWidth={1.8} />
      </Link>
      <form
        role="search"
        onSubmit={onSearch}
        className="hidden h-10 min-w-[200px] flex-[0_1_340px] items-center gap-2 rounded-lg border border-input bg-muted px-3 text-muted-foreground focus-within:border-info focus-within:ring-2 focus-within:ring-info/30 md:flex"
      >
        <Search className="h-4 w-4 flex-none" strokeWidth={1.8} />
        <input
          ref={searchRef}
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          aria-label="워크스페이스 검색"
          placeholder="워크스페이스 검색"
          className="min-w-0 flex-1 border-0 bg-transparent text-[13px] text-foreground outline-none placeholder:text-muted-foreground"
        />
        <kbd className="rounded border border-input bg-card px-1.5 font-mono text-xs text-ink-2 dark:text-muted-foreground">⌘K</kbd>
      </form>

      <div className="flex items-center gap-2">
        <Button variant="outline" size="icon" className="h-11 w-11 md:h-9 md:w-9" onClick={toggleTheme} aria-label="테마 바꾸기">
          {theme === 'light' ? <Moon className="h-4 w-4" /> : <Sun className="h-4 w-4" />}
        </Button>
        <UserMenu />
      </div>
    </header>
  )
}
