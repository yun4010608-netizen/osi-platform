import { useEffect, useRef, type ElementType } from 'react'
import { Link, useLocation } from 'react-router-dom'
import {
  ArrowRightLeft,
  Folder,
  Layers,
  LayoutGrid,
  Plug,
  Settings2,
  ShieldCheck,
  Users,
  X,
} from 'lucide-react'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useAuth } from '@/hooks/useAuth'
import { usePlatformHealth } from '@/hooks/usePlatformHealth'
import { useTeamManagementAccess } from '@/hooks/useTeamManagementAccess'
import { OsiMark } from '@/components/osi/OsiMark'
import { cn } from '@/lib/utils'
import { inertProps } from '@/hooks/useMediaQuery'
import {
  SETTINGS_TABS, sectionHref, sectionOf, settingsSections,
  type SettingsSection, type SettingsSectionKey, type SettingsTab,
} from '@/lib/settings-nav'
import type { OsiPermission, OsiRole } from '@/types'

interface NavItem {
  label: string
  icon: ElementType
  /** 볼 수 없으면 null */
  to: string | null
  /** /settings?tab=… 묶음 (주소는 같고 탭으로 나뉜다) */
  section?: SettingsSectionKey
}

interface NavGroup {
  label: string
  items: NavItem[]
}

/**
 * 주 메뉴 (디자인: 운영 · 거버넌스 · 관리). 설정 묶음은 볼 수 있는 탭이 있을 때만 보이고,
 * 그 묶음에서 처음 볼 수 있는 탭으로 간다 (예: 팀 관리자는 사용자 · 팀 → 팀).
 */
function navGroups(sections: SettingsSection[], has: (p: OsiPermission) => boolean): NavGroup[] {
  const settings = (key: SettingsSectionKey) => sectionHref(sections, key)
  return [
    {
      label: '운영',
      items: [
        { label: '개요', icon: LayoutGrid, to: '/' },
        { label: '워크스페이스', icon: Layers, to: '/workspaces' },
        { label: '프로젝트', icon: Folder, to: has('project:read') ? '/projects' : null },
      ],
    },
    {
      label: '거버넌스',
      items: [{ label: '정책', icon: ShieldCheck, to: settings('policy'), section: 'policy' }],
    },
    {
      label: '관리',
      items: [
        { label: '조직', icon: Settings2, to: settings('org'), section: 'org' },
        { label: '사용자 · 팀', icon: Users, to: settings('people'), section: 'people' },
        { label: '연동 · 런타임', icon: Plug, to: settings('integrations'), section: 'integrations' },
        { label: 'TFC 마이그레이션', icon: ArrowRightLeft, to: has('user:manage') ? '/migration' : null },
      ],
    },
  ]
}

const ROLE_LABEL: Record<OsiRole, string> = {
  administrator: 'administrator',
  operator: 'operator',
  viewer: 'viewer',
}

function initials(name: string): string {
  const parts = name.split(/[\s._-]+/).filter(Boolean)
  const letters = parts.length > 1 ? parts[0][0] + parts[1][0] : name.slice(0, 2)
  return letters.toUpperCase()
}

interface SidebarProps {
  org: { name: string } | null
  open: boolean
  /** 서랍(md 미만)으로 쓰이는가 */
  mobile?: boolean
  onClose: () => void
}

/** 관제 레일 (어두운 사이드바): 브랜드 · 조직 · 주 메뉴 · 플랫폼 상태 · 계정 */
export function Sidebar({ org, open, mobile = false, onClose }: SidebarProps) {
  const asideRef = useRef<HTMLElement>(null)
  const location = useLocation()
  const { hasPermission, userRole } = useOsiAuth()
  const { user } = useAuth()
  const { canAccess: canManageTeams } = useTeamManagementAccess()
  const health = usePlatformHealth()
  const sections = settingsSections({
    isAdmin: hasPermission('user:manage'),
    canReadOrg: hasPermission('org:read'),
    canManageTeams,
  })
  const groups = navGroups(sections, hasPermission)
  const tabParam = new URLSearchParams(location.search).get('tab') as SettingsTab | null
  const currentSection = location.pathname === '/settings'
    ? sectionOf(tabParam && SETTINGS_TABS.includes(tabParam) ? tabParam : 'org')
    : null

  const isActive = (item: NavItem) => {
    if (item.section) return item.section === currentSection
    const path = item.to ?? ''
    return path === '/' ? location.pathname === '/' : location.pathname.startsWith(path)
  }
  const visible = (item: NavItem) => item.to !== null

  // 모바일 서랍을 열면 첫 링크로 포커스를 옮긴다
  useEffect(() => {
    if (open && mobile) asideRef.current?.querySelector<HTMLElement>('a, button')?.focus()
  }, [open, mobile])

  // 모바일 서랍은 Esc 로 닫는다
  useEffect(() => {
    if (!open) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  return (
    <>
      {open && <div className="fixed inset-0 z-40 bg-black/50 md:hidden" onClick={onClose} />}

      {/* 닫힌 서랍은 화면 밖에 있으므로 Tab 이 들어가지 않게 한다 */}
      <aside
        ref={asideRef}
        aria-label="주 메뉴"
        {...inertProps(mobile && !open)}
        className={cn(
          'on-console fixed inset-y-0 left-0 z-50 flex w-60 flex-col gap-[22px] overflow-y-auto bg-console px-3.5 pb-[18px] pt-5 text-rail-text transition-transform duration-200 dark:border-r dark:border-rail-line md:static md:translate-x-0',
          open ? 'translate-x-0' : '-translate-x-full',
        )}
      >
        <div className="flex items-center justify-between gap-2">
          <Link
            to="/"
            onClick={onClose}
            aria-label="개요로 이동"
            className="flex items-center gap-2.5 px-2 py-1 text-white"
          >
            <OsiMark size={28} />
            <span className="flex items-baseline gap-1.5">
              <span className="text-lg font-bold tracking-[-0.02em]">osi</span>
              <span className="font-mono text-xs text-rail-dim">platform</span>
            </span>
          </Link>
          <button
            type="button"
            onClick={onClose}
            aria-label="메뉴 닫기"
            className="inline-flex h-11 w-11 items-center justify-center rounded-md text-rail-text hover:text-white md:hidden"
          >
            <X className="h-5 w-5" aria-hidden="true" />
          </button>
        </div>

        {org && (
          <div className="flex min-h-12 w-full items-center gap-2.5 rounded-lg border border-rail-line bg-rail px-2.5 py-2 text-[13px] text-rail-bright">
            <span className="flex h-[26px] w-[26px] flex-none items-center justify-center rounded-badge bg-rail-chip text-xs font-bold text-signal">
              {initials(org.name)}
            </span>
            <span className="flex min-w-0 flex-1 flex-col leading-tight">
              <span className="truncate font-semibold">{org.name}</span>
              <span className="text-xs text-rail-dim">조직 · {ROLE_LABEL[userRole]}</span>
            </span>
          </div>
        )}

        <nav aria-label="주 메뉴" className="flex flex-col gap-[18px]">
          {groups.map((group) => {
            const items = group.items.filter(visible)
            if (items.length === 0) return null
            return (
              <div key={group.label} className="flex flex-col gap-0.5">
                <p className="mb-1.5 px-2.5 text-xs font-semibold tracking-[0.06em] text-rail-label">{group.label}</p>
                {items.map((item) => {
                  const Icon = item.icon
                  const active = isActive(item)
                  return (
                    <Link
                      key={item.label}
                      to={item.to ?? '/'}
                      onClick={onClose}
                      aria-current={active ? 'page' : undefined}
                      className={cn(
                        'flex min-h-[38px] items-center gap-2.5 rounded-[7px] px-2.5 text-sm font-medium transition-colors',
                        active ? 'bg-rail-active text-white' : 'text-rail-text hover:bg-rail hover:text-white',
                      )}
                    >
                      <Icon className={cn('h-4 w-4', active && 'text-signal')} strokeWidth={1.8} />
                      {item.label}
                    </Link>
                  )
                })}
              </div>
            )
          })}
        </nav>

        <div className="mt-auto flex flex-col gap-2.5">
          {health && (
            <div className="flex items-center gap-2 px-2.5 text-xs text-rail-text">
              <span
                aria-hidden="true"
                className={cn('h-2 w-2 rounded-full', health.allOk ? 'bg-[#4ADE80]' : 'bg-warning-dot')}
              />
              {health.allOk
                ? '모든 서비스 정상'
                : `확인 필요: ${health.services.filter((s) => !s.ok).map((s) => s.label).join(', ')}`}
            </div>
          )}
          {user && (
            <Link
              to="/account"
              onClick={onClose}
              className="flex min-h-12 items-center gap-2.5 rounded-lg border-t border-rail-active px-2.5 py-1.5 text-rail-bright hover:bg-rail"
            >
              <span className="flex h-[30px] w-[30px] flex-none items-center justify-center rounded-full bg-rail-chip text-xs font-semibold text-white">
                {initials(user.name || user.username)}
              </span>
              <span className="flex min-w-0 flex-col text-[13px] leading-tight">
                <span className="truncate font-semibold">{user.name || user.username}</span>
                <span className="truncate text-xs text-rail-dim">{user.email}</span>
              </span>
            </Link>
          )}
        </div>
      </aside>
    </>
  )
}
