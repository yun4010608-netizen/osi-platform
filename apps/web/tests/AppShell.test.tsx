/**
 * 앱 틀: 관제 레일(주 메뉴 · 권한별 노출 · 현재 위치 · 플랫폼 상태)과 상단 바(경로 · 검색)
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import type { OsiPermission, OsiRole } from '../src/types'

const auth: { role: OsiRole; permissions: OsiPermission[] } = { role: 'administrator', permissions: [] }
vi.mock('@/contexts/OsiAuthContext', () => ({
  useOsiAuth: () => ({
    userRole: auth.role,
    hasPermission: (p: OsiPermission) => auth.permissions.includes(p),
  }),
}))

const account: { teams: { team_role: string }[] } = { teams: [] }
vi.mock('@/hooks/useAuth', () => ({
  useAuth: () => ({ user: { username: 'owen', name: 'Owen', email: 'owen@example.com', teams: account.teams } }),
}))

const health: { value: unknown } = { value: null }
vi.mock('@/hooks/usePlatformHealth', () => ({
  usePlatformHealth: () => health.value,
}))

vi.mock('@/hooks/useTheme', () => ({
  useTheme: () => ({ theme: 'light', toggleTheme: vi.fn() }),
}))

vi.mock('../src/components/layout/UserMenu', () => ({
  UserMenu: () => <div data-testid="user-menu" />,
}))

import { Sidebar } from '../src/components/layout/Sidebar'
import { Header } from '../src/components/layout/Header'

function renderSidebar(path = '/') {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Sidebar org={{ name: 'owen-infra' }} open={false} onClose={vi.fn()} />
    </MemoryRouter>,
  )
}

beforeEach(() => {
  auth.role = 'administrator'
  auth.permissions = ['project:read', 'org:read', 'user:manage']
  account.teams = []
  health.value = null
})

describe('Sidebar', () => {
  it('shows every group to an administrator', () => {
    renderSidebar()
    const nav = screen.getByRole('navigation', { name: '주 메뉴' })
    for (const name of ['개요', '워크스페이스', '프로젝트', '정책', '조직', '사용자 · 팀', '연동 · 런타임', 'TFC 마이그레이션']) {
      expect(within(nav).getByRole('link', { name })).toBeDefined()
    }
  })

  it('hides admin-only and unpermitted items from a viewer', () => {
    auth.role = 'viewer'
    auth.permissions = ['project:read']
    renderSidebar()
    const nav = screen.getByRole('navigation', { name: '주 메뉴' })
    expect(within(nav).getByRole('link', { name: '워크스페이스' })).toBeDefined()
    expect(within(nav).queryByRole('link', { name: '정책' })).toBeNull()
    expect(within(nav).queryByRole('link', { name: '사용자 · 팀' })).toBeNull()
    expect(within(nav).queryByRole('link', { name: 'TFC 마이그레이션' })).toBeNull()
    // 거버넌스 묶음은 항목이 없으면 이름도 숨긴다
    expect(within(nav).queryByText('거버넌스')).toBeNull()
  })

  it('sends a team admin straight to the teams tab (Req 14.2)', () => {
    auth.role = 'operator'
    auth.permissions = ['project:read', 'org:read']
    account.teams = [{ team_role: 'admin' }]
    renderSidebar()
    expect(screen.getByRole('link', { name: '사용자 · 팀' }).getAttribute('href')).toBe('/settings?tab=teams')
    expect(screen.getByRole('link', { name: '연동 · 런타임' }).getAttribute('href')).toBe('/settings?tab=runs')
    expect(screen.queryByRole('link', { name: '정책' })).toBeNull()
  })

  it('marks the current section, including settings tabs', () => {
    renderSidebar('/workspaces/ws-1')
    expect(screen.getByRole('link', { name: '워크스페이스' }).getAttribute('aria-current')).toBe('page')
    expect(screen.getByRole('link', { name: '개요' }).getAttribute('aria-current')).toBeNull()
  })

  it('marks 사용자 · 팀 for the teams tab of settings', () => {
    renderSidebar('/settings?tab=teams')
    expect(screen.getByRole('link', { name: '사용자 · 팀' }).getAttribute('aria-current')).toBe('page')
    expect(screen.getByRole('link', { name: '조직' }).getAttribute('aria-current')).toBeNull()
  })

  it('shows the organization, the account and platform health', () => {
    health.value = { services: [{ key: 'api', label: 'API', ok: true }, { key: 'lock-manager', label: '잠금 · DynamoDB', ok: false }], allOk: false, checkedAt: new Date() }
    renderSidebar()
    expect(screen.getByText('owen-infra')).toBeDefined()
    expect(screen.getByText('확인 필요: 잠금 · DynamoDB')).toBeDefined()
    expect(screen.getByRole('link', { name: /Owen/ }).getAttribute('href')).toBe('/account')
  })

  it('says all services are fine only when the gateway says so', () => {
    health.value = { services: [{ key: 'api', label: 'API', ok: true }], allOk: true, checkedAt: new Date() }
    renderSidebar()
    expect(screen.getByText('모든 서비스 정상')).toBeDefined()
  })
})

function LocationProbe() {
  const location = useLocation()
  return <p data-testid="location">{location.pathname + location.search}</p>
}

describe('Header', () => {
  function renderHeader(path: string) {
    return render(
      <MemoryRouter initialEntries={[path]}>
        <Header orgName="owen-infra" onToggleSidebar={vi.fn()} />
        <Routes>
          <Route path="*" element={<LocationProbe />} />
        </Routes>
      </MemoryRouter>,
    )
  }

  it('shows the organization and section in the breadcrumb', () => {
    renderHeader('/projects/p-1')
    const crumbs = screen.getByRole('navigation', { name: '경로' })
    expect(crumbs.textContent).toBe('owen-infra/프로젝트')
  })

  it('searches workspaces by name', () => {
    renderHeader('/')
    const input = screen.getByRole('searchbox', { name: '워크스페이스 검색' })
    fireEvent.change(input, { target: { value: 'prod eks' } })
    fireEvent.submit(screen.getByRole('search'))
    expect(screen.getByTestId('location').textContent).toBe('/workspaces?q=prod%20eks')
  })

  it('focuses the search with ⌘K', () => {
    renderHeader('/')
    fireEvent.keyDown(window, { key: 'k', metaKey: true })
    expect(document.activeElement).toBe(screen.getByRole('searchbox', { name: '워크스페이스 검색' }))
  })
})
