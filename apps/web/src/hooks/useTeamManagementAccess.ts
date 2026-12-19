import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useAuth } from '@/hooks/useAuth'

export interface TeamManagementAccess {
  /** 조직 관리자 여부 (global `administrator`) */
  isOrgAdmin: boolean
  /**
   * 팀 관리자 여부 — 조직 관리자가 아니면서 team_role=admin 인 팀을 1개 이상
   * 보유한 경우.
   */
  isTeamAdmin: boolean
  /** 팀 관리 화면(설정 > 팀 관리) 접근 가능 여부 */
  canAccess: boolean
  /** 판정 로딩 여부 (하위 호환용; /me 기반이라 항상 false) */
  loading: boolean
  /** 에러 메시지 (하위 호환용; 항상 null) */
  error: string | null
}

/**
 * 팀 관리 화면(설정 > 팀 관리)의 권한 스코프를 결정한다.
 *
 * 권한 판정은 `/auth/me` 응답의 `teams`(각 팀의 `team_role` 포함)를 사용한다.
 * 별도로 `/admin/teams` 를 호출하지 않으므로, 프로젝트/대시보드 등 팀 관리와
 * 무관한 화면에서 admin 엔드포인트를 때리지 않는다.
 *
 * - 조직 관리자(global `administrator`) → 전체 로스터 + "팀 생성"
 * - 팀 관리자(team_role=admin 팀 보유) → 관리 대상 팀만, 생성 불가
 * - 그 외 → 접근 불가
 *
 * 클라이언트 게이팅은 UX용이며, 실제 강제는 서버가 담당한다.
 *
 * **Validates: Requirements 14.1, 14.2, 14.3**
 */
export function useTeamManagementAccess(): TeamManagementAccess {
  const { userRole } = useOsiAuth()
  const { user } = useAuth()

  const isOrgAdmin = userRole === 'administrator'
  const adminTeamCount = (user?.teams ?? []).filter(
    (t) => t.team_role === 'admin',
  ).length
  const isTeamAdmin = !isOrgAdmin && adminTeamCount > 0
  const canAccess = isOrgAdmin || isTeamAdmin

  return { isOrgAdmin, isTeamAdmin, canAccess, loading: false, error: null }
}
