import { useEffect, useState } from 'react'
import { workspaceApi } from '@/services/workspace-api'

/**
 * 현재 사용자가 해당 워크스페이스에서 실제로 수행 가능한 액션을 백엔드에서 조회한다.
 * 백엔드 2-tier 인가(전역 role ceiling + 팀/유저 권한)를 그대로 반영하므로,
 * 전역 role 이나 team_role 만으로 추정하지 않고 정확한 권한으로 UI 를 게이팅할 수 있다.
 */
export function useWorkspacePermissions(workspaceId: string) {
  const [actions, setActions] = useState<string[]>([])
  const [canManageVariables, setCanManageVariables] = useState(false)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let cancelled = false
    workspaceApi
      .getPermissions(workspaceId)
      .then(({ data }) => {
        if (cancelled) return
        setActions(data.actions ?? [])
        setCanManageVariables(!!data.can_manage_variables)
      })
      .catch(() => {
        if (cancelled) return
        setActions([])
        setCanManageVariables(false)
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [workspaceId])

  return { actions, canManageVariables, loading }
}
