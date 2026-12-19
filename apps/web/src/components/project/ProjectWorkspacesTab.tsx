import { useCallback, useEffect, useState } from 'react'
import { WorkspaceTable } from '@/components/workspace/WorkspaceTable'
import { projectApi } from '@/services/project-api'
import type { Workspace } from '@/types'

interface ProjectWorkspacesTabProps {
  projectId: string
}

/** 프로젝트 워크스페이스 목록 (새 워크스페이스는 프로젝트 머리의 버튼으로 만든다) */
export function ProjectWorkspacesTab({ projectId }: ProjectWorkspacesTabProps) {
  const [workspaces, setWorkspaces] = useState<Workspace[]>([])
  const [loading, setLoading] = useState(true)

  const fetch = useCallback(async () => {
    setLoading(true)
    try {
      const { data } = await projectApi.listWorkspaces(projectId)
      setWorkspaces(Array.isArray(data) ? data : [])
    } catch {
      setWorkspaces([])
    } finally {
      setLoading(false)
    }
  }, [projectId])

  useEffect(() => { fetch() }, [fetch])

  return (
    <section aria-label="프로젝트 워크스페이스" className="overflow-hidden rounded-card border bg-card">
      <WorkspaceTable
        workspaces={workspaces}
        loading={loading}
        emptyText="이 프로젝트에 워크스페이스가 없습니다."
        showProject={false}
      />
    </section>
  )
}
