import type { Crumb } from '@/contexts/BreadcrumbContext'

/** 경로 → 구역 이름과 주소 (상단 경로 표시). 주 메뉴와 같은 이름을 쓴다. */
const SECTIONS: [string, string][] = [
  ['/workspaces', '워크스페이스'],
  ['/runs', '워크스페이스'],
  ['/projects', '프로젝트'],
  ['/migration', 'TFC 마이그레이션'],
  ['/account', '계정'],
  ['/cli', 'CLI 토큰'],
]

/** 설정 화면은 탭이 속한 묶음 이름 (주 메뉴의 조직 · 사용자 · 팀 · 연동 · 런타임 · 정책) */
const SETTINGS_SECTION: Record<string, string> = {
  org: '조직',
  members: '조직',
  users: '사용자 · 팀',
  teams: '사용자 · 팀',
  auth: '연동 · 런타임',
  vcs: '연동 · 런타임',
  backend: '연동 · 런타임',
  runs: '연동 · 런타임',
  policy: '정책',
}

export function sectionCrumb(pathname: string, search: string): Crumb {
  if (pathname === '/') return { label: '개요' }
  if (pathname.startsWith('/settings')) {
    const tab = new URLSearchParams(search).get('tab') ?? 'org'
    return { label: SETTINGS_SECTION[tab] ?? '조직' }
  }
  const found = SECTIONS.find(([prefix]) => pathname.startsWith(prefix))
  return found ? { label: found[1], to: found[0] === '/runs' ? '/workspaces' : found[0] } : { label: '페이지 없음' }
}
