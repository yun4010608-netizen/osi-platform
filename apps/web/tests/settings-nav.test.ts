/**
 * 설정 묶음 노출 규칙 (주 메뉴 · 설정 화면 밑줄 탭)
 * **Validates: Requirements 14.1, 14.2, 14.3** (팀 관리 진입점)
 */
import { describe, it, expect } from 'vitest'
import { sectionHref, sectionOf, settingsSections } from '../src/lib/settings-nav'

const keys = (access: Parameters<typeof settingsSections>[0]) =>
  settingsSections(access).map((s) => [s.key, s.tabs.map((t) => t.key)])

describe('settingsSections', () => {
  it('조직 관리자는 모든 묶음과 탭을 본다 (Req 14.1)', () => {
    expect(keys({ isAdmin: true, canReadOrg: true, canManageTeams: true })).toEqual([
      ['org', ['org', 'members']],
      ['people', ['users', 'teams']],
      ['integrations', ['auth', 'vcs', 'backend', 'runs']],
      ['policy', ['policy']],
    ])
  })

  it('팀 관리자(비조직관리자)는 사용자 · 팀에서 "팀" 만 본다 (Req 14.2)', () => {
    const sections = settingsSections({ isAdmin: false, canReadOrg: true, canManageTeams: true })
    expect(sections.find((s) => s.key === 'people')?.tabs.map((t) => t.key)).toEqual(['teams'])
    expect(sections.find((s) => s.key === 'policy')).toBeUndefined()
    expect(sections.find((s) => s.key === 'integrations')?.tabs.map((t) => t.key)).toEqual(['runs'])
    expect(sectionHref(sections, 'people')).toBe('/settings?tab=teams')
  })

  it('둘 다 아니면 팀 관리를 제공하지 않는다 (Req 14.3)', () => {
    const sections = settingsSections({ isAdmin: false, canReadOrg: true, canManageTeams: false })
    expect(sections.find((s) => s.key === 'people')).toBeUndefined()
    expect(sectionHref(sections, 'people')).toBeNull()
  })

  it('org:read 가 없으면 조직 묶음도 없다', () => {
    expect(settingsSections({ isAdmin: false, canReadOrg: false, canManageTeams: false })).toEqual([])
  })
})

describe('sectionOf', () => {
  it('maps every tab to its group', () => {
    expect(sectionOf('members')).toBe('org')
    expect(sectionOf('teams')).toBe('people')
    expect(sectionOf('auth')).toBe('integrations')
    expect(sectionOf('runs')).toBe('integrations')
    expect(sectionOf('policy')).toBe('policy')
  })
})
