import { useCallback, useEffect, useState } from 'react'
import { projectApi } from '@/services/project-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type { Project } from '@/types'

export function useProjects() {
  const [projects, setProjects] = useState<Project[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const fetch = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await projectApi.list()
      setProjects(data.items ?? [])
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '프로젝트 목록을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { fetch() }, [fetch])

  return { projects, loading, error, refetch: fetch }
}

export function useProject(id: string | undefined) {
  const [project, setProject] = useState<Project | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

   
  useEffect(() => {
    if (!id) return
    // eslint-disable-next-line react-hooks/set-state-in-effect -- data fetching pattern
    setLoading(true)
    projectApi.get(id)
      .then(({ data }) => setProject(data))
      .catch((e: unknown) => setError(getApiErrorMessage(e, '프로젝트를 불러올 수 없습니다.')))
      .finally(() => setLoading(false))
  }, [id])

  // 설정에서 바꾼 뒤 다시 읽지 않고 응답으로 바로 바꾼다
  return { project, loading, error, setProject }
}
