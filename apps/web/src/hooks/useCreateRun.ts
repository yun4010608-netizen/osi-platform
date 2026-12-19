import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { runApi } from '@/services/run-api'
import { useToast } from '@/hooks/use-toast'
import { getApiErrorMessage } from '@/utils/api-error'
import type { Run } from '@/types'

export function useCreateRun() {
  const [loading, setLoading] = useState(false)
  const navigate = useNavigate()
  const { toast } = useToast()

  const createRun = async (
    workspaceId: string,
    operation: 'plan' | 'apply' | 'destroy',
  ): Promise<Run | null> => {
    setLoading(true)
    try {
      const { data } = await runApi.create({
        workspace_id: workspaceId,
        operation,
      })
      toast({ title: 'Run이 생성되었습니다.' })
      // 워크스페이스 내 인라인 Run 상세로 이동
      navigate(`/workspaces/${workspaceId}?tab=runs&run=${data.id}`)
      return data
    } catch (e: unknown) {
      toast({
        variant: 'destructive',
        title: 'Run 생성 실패',
        description: getApiErrorMessage(e, 'Run을 생성할 수 없습니다.'),
      })
      return null
    } finally {
      setLoading(false)
    }
  }

  return { createRun, loading }
}
