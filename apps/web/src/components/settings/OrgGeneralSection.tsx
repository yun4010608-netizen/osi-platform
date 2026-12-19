import { useEffect } from 'react'
import { Skeleton } from '@/components/ui/skeleton'
import { useOrganization } from '@/hooks/useOrganization'
import { OrgSettingsTab } from '@/components/org/OrgSettingsTab'

/** 조직 일반 — 설정 화면의 조직 묶음 */
export function OrgGeneralSection() {
  const { org, loading, error, refetch } = useOrganization()

  // 이름 변경이 진행 중이면 끝날 때까지 5초마다 다시 읽는다
  const pending = org?.pending_name
  useEffect(() => {
    if (!pending) return
    const timer = setInterval(refetch, 5000)
    return () => clearInterval(timer)
  }, [pending, refetch])

  if (loading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-64" />
        <Skeleton className="h-64 w-full" />
      </div>
    )
  }

  if (error || !org) {
    return (
      <div className="text-sm text-destructive">
        {error || 'Organization을 찾을 수 없습니다.'}
      </div>
    )
  }

  return <OrgSettingsTab org={org} onChanged={refetch} />
}
