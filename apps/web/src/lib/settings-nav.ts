/**
 * 설정 화면 묶음 (주 메뉴의 관리 · 거버넌스 항목과 같은 이름).
 * 한 묶음 안의 화면은 밑줄 탭으로 오간다. 주소는 예전과 같은 /settings?tab=… 이다.
 *
 * 노출 규칙 (서버가 실제로 강제하고, 여기는 화면 안내용):
 * - 조직 관리자(user:manage): 전부
 * - 팀 관리자(조직 관리자 아님): 사용자 · 팀 묶음의 "팀" 만 (Req 14.2)
 * - org:read (또는 조직 관리자): 조직 일반 · 멤버, 실행 런타임
 */
export const SETTINGS_TABS = ['org', 'members', 'runs', 'auth', 'users', 'teams', 'backend', 'vcs', 'policy'] as const
export type SettingsTab = (typeof SETTINGS_TABS)[number]

export type SettingsSectionKey = 'org' | 'people' | 'integrations' | 'policy'

export interface SettingsSection {
  key: SettingsSectionKey
  title: string
  description: string
  tabs: { key: SettingsTab; label: string }[]
}

export interface SettingsAccess {
  /** user:manage */
  isAdmin: boolean
  /** org:read */
  canReadOrg: boolean
  /** 조직 관리자이거나 팀 관리자 */
  canManageTeams: boolean
}

export function settingsSections({ isAdmin, canReadOrg, canManageTeams }: SettingsAccess): SettingsSection[] {
  const sections: SettingsSection[] = [
    {
      key: 'org',
      title: '조직',
      description: '조직 이름과 멤버를 관리합니다',
      tabs: canReadOrg || isAdmin ? [{ key: 'org', label: '일반' }, { key: 'members', label: '멤버' }] : [],
    },
    {
      key: 'people',
      title: '사용자 · 팀',
      description: '플랫폼 사용자와 팀, 팀이 가진 권한을 관리합니다',
      tabs: [
        ...(isAdmin ? [{ key: 'users' as const, label: '사용자' }] : []),
        ...(canManageTeams ? [{ key: 'teams' as const, label: '팀' }] : []),
      ],
    },
    {
      key: 'integrations',
      title: '연동 · 런타임',
      description: '로그인 방식, VCS, State 저장소, 실행 런타임을 설정합니다',
      tabs: [
        ...(isAdmin
          ? [
              { key: 'auth' as const, label: '로그인' },
              { key: 'vcs' as const, label: 'VCS' },
              { key: 'backend' as const, label: 'State · 잠금' },
            ]
          : []),
        ...(canReadOrg || isAdmin ? [{ key: 'runs' as const, label: '실행 런타임' }] : []),
      ],
    },
    {
      key: 'policy',
      title: '정책',
      description: 'Plan 마다 검사하는 정책을 관리합니다',
      tabs: isAdmin ? [{ key: 'policy', label: '정책' }] : [],
    },
  ]
  return sections.filter((s) => s.tabs.length > 0)
}

/** 탭이 속한 묶음 */
export function sectionOf(tab: SettingsTab): SettingsSectionKey {
  if (tab === 'org' || tab === 'members') return 'org'
  if (tab === 'users' || tab === 'teams') return 'people'
  if (tab === 'policy') return 'policy'
  return 'integrations'
}

/** 묶음의 첫 화면 주소 (주 메뉴 링크). 볼 수 있는 탭이 없으면 null. */
export function sectionHref(sections: SettingsSection[], key: SettingsSectionKey): string | null {
  const section = sections.find((s) => s.key === key)
  return section ? `/settings?tab=${section.tabs[0].key}` : null
}
