import { describe, test, expect, vi, beforeEach } from 'vitest'
import { renderHook } from '@testing-library/react'
import type { OsiRole, TeamRole } from '@/types'

/**
 * Feature: team-access-enforcement
 * Task 21: 권한별 팀 관리 화면 스코핑
 *
 * 팀 관리 화면 접근 권한 판정을 검증한다. 판정은 `/auth/me` 응답의
 * teams(team_role 포함)를 사용한다(별도 /admin/teams 호출 없음):
 * - 조직 관리자(administrator) → isOrgAdmin, canAccess
 * - 팀 관리자(비조직관리자 + team_role=admin 팀 ≥ 1) → isTeamAdmin, canAccess
 * - 그 외 → 접근 불가
 *
 * **Validates: Requirements 14.1, 14.2, 14.3**
 */

const mockUseOsiAuth = vi.fn()
vi.mock('@/contexts/OsiAuthContext', () => ({
  useOsiAuth: () => mockUseOsiAuth(),
}))

const mockUseAuth = vi.fn()
vi.mock('@/hooks/useAuth', () => ({
  useAuth: () => mockUseAuth(),
}))

import { useTeamManagementAccess } from './useTeamManagementAccess'

function setAuth(role: OsiRole) {
  mockUseOsiAuth.mockReturnValue({
    userRole: role,
    hasPermission: () => false,
    isAuthenticated: true,
  })
}

/** /me 응답의 teams(team_role 포함)를 흉내낸다. */
function setUserTeams(roles: TeamRole[]) {
  mockUseAuth.mockReturnValue({
    user: {
      username: 'u',
      teams: roles.map((team_role, i) => ({
        id: `t${i}`,
        name: `team-${i}`,
        team_role,
      })),
    },
  })
}

describe('useTeamManagementAccess', () => {
  beforeEach(() => {
    mockUseOsiAuth.mockReset()
    mockUseAuth.mockReset()
  })

  test('조직 관리자는 팀 유무와 무관하게 전체 접근 권한을 갖는다 (Req 14.1)', () => {
    setAuth('administrator')
    setUserTeams([])

    const { result } = renderHook(() => useTeamManagementAccess())

    expect(result.current.isOrgAdmin).toBe(true)
    expect(result.current.isTeamAdmin).toBe(false)
    expect(result.current.canAccess).toBe(true)
  })

  test('비조직관리자가 team_role=admin 팀을 가지면 팀 관리자로 접근 가능하다 (Req 14.2)', () => {
    setAuth('operator')
    setUserTeams(['admin', 'member'])

    const { result } = renderHook(() => useTeamManagementAccess())

    expect(result.current.isOrgAdmin).toBe(false)
    expect(result.current.isTeamAdmin).toBe(true)
    expect(result.current.canAccess).toBe(true)
  })

  test('멤버(team_role=member)만 있으면 팀 관리자가 아니다', () => {
    setAuth('operator')
    setUserTeams(['member', 'member'])

    const { result } = renderHook(() => useTeamManagementAccess())

    expect(result.current.isTeamAdmin).toBe(false)
    expect(result.current.canAccess).toBe(false)
  })

  test('조직 관리자도 아니고 admin 팀도 없으면 접근 불가 (Req 14.3)', () => {
    setAuth('viewer')
    setUserTeams([])

    const { result } = renderHook(() => useTeamManagementAccess())

    expect(result.current.isOrgAdmin).toBe(false)
    expect(result.current.isTeamAdmin).toBe(false)
    expect(result.current.canAccess).toBe(false)
  })
})
