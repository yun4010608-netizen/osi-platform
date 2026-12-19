import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { projectApi } from '@/services/project-api'
import { useTeams } from '@/hooks/useTeams'
import type { ProjectTeamAssignment } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface ProjectTeamsTabProps {
  projectId: string
}

/** 팀 게이트 부여 시 사용하는 access_level. 2-tier 모델에서 team access_level 은
 * 인가 결정에서 무시되며(게이트는 boolean), 스키마 검증용으로만 전송한다. */
const GATE_ACCESS_LEVEL = 'read'

/** 권한 레벨이 허용하는 일 (서버 LEVEL_TO_ACTIONS 와 같다) */
const LEVEL_MATRIX: { label: string; levels: boolean[] }[] = [
  { label: '워크스페이스 · Run · State 보기', levels: [true, true, true, true] },
  { label: 'Plan 실행', levels: [false, true, true, true] },
  { label: 'Apply 승인 · 실행', levels: [false, false, true, true] },
  { label: '변수 · 설정 · 잠금 해제 · 팀 관리', levels: [false, false, false, true] },
]

/** 프로젝트 팀 접근: 접근을 허용한 팀(게이트) · 팀 추가 · 레벨이 허용하는 일 */
export function ProjectTeamsTab({ projectId }: ProjectTeamsTabProps) {
  const { teams } = useTeams()
  const [assignments, setAssignments] = useState<ProjectTeamAssignment[]>([])
  const [loading, setLoading] = useState(true)
  const [removing, setRemoving] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [newTeamId, setNewTeamId] = useState('')
  const [adding, setAdding] = useState(false)

  const teamName = (teamId: string) => teams.find((t) => t.id === teamId)?.name ?? teamId

  const fetchAssignments = useCallback(async () => {
    setLoading(true)
    try {
      const { data } = await projectApi.listTeams(projectId)
      setAssignments(Array.isArray(data.items) ? data.items : [])
    } catch {
      setAssignments([])
    } finally {
      setLoading(false)
    }
  }, [projectId])

  useEffect(() => { fetchAssignments() }, [fetchAssignments])

  async function handleRemove(teamId: string) {
    setRemoving(teamId)
    setError(null)
    try {
      await projectApi.removeTeam(projectId, teamId)
      await fetchAssignments()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '팀 제거에 실패했습니다.'))
    } finally {
      setRemoving(null)
    }
  }

  async function handleAdd(e: FormEvent) {
    e.preventDefault()
    if (!newTeamId) return
    setAdding(true)
    setError(null)
    try {
      await projectApi.assignTeam(projectId, newTeamId, GATE_ACCESS_LEVEL)
      setNewTeamId('')
      await fetchAssignments()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '팀 게이트 추가에 실패했습니다.'))
    } finally {
      setAdding(false)
    }
  }

  const available = teams.filter((t) => !assignments.some((a) => a.team_id === t.id))

  return (
    <div className="flex flex-col gap-5">
      <section aria-labelledby="prj-teams" className="overflow-hidden rounded-card border bg-card">
        <div className="flex flex-wrap items-center justify-between gap-2 px-5 py-4">
          <h2 id="prj-teams" className="text-base font-semibold">
            팀 접근 <span className="font-medium text-muted-foreground">{assignments.length}</span>
          </h2>
          <span className="text-xs text-muted-foreground">프로젝트 안의 모든 워크스페이스에 적용됩니다</span>
        </div>

        {loading ? (
          <div className="space-y-2 px-5 pb-5">
            {Array.from({ length: 3 }).map((_, i) => (
              <Skeleton key={i} className="h-10 w-full" />
            ))}
          </div>
        ) : assignments.length === 0 ? (
          <p className="border-t border-line-soft px-5 py-8 text-center text-sm text-muted-foreground dark:border-border">
            할당된 팀이 없습니다.
          </p>
        ) : (
          <table className="w-full border-collapse text-[13px]">
            <thead>
              <tr className="bg-muted text-left text-xs text-muted-foreground">
                <th scope="col" className="px-5 py-2.5 font-medium">팀</th>
                <th scope="col" className="px-3 py-2.5 font-medium">접근</th>
                <th scope="col" className="px-5 py-2.5 font-medium"><span className="sr-only">작업</span></th>
              </tr>
            </thead>
            <tbody>
              {assignments.map((a) => {
                const name = a.team_name || teamName(a.team_id)
                return (
                  <tr key={a.team_id} className="border-t border-line-soft dark:border-border">
                    <td className="px-5 py-3 font-medium">{name}</td>
                    <td className="px-3 py-3">
                      <span className="inline-flex items-center gap-1.5 rounded-full bg-success-bg px-2.5 py-0.5 text-xs font-semibold text-success">
                        <span aria-hidden="true" className="h-1.5 w-1.5 rounded-full bg-success" />
                        접근 허용
                      </span>
                    </td>
                    <td className="px-5 py-3 text-right">
                      <Button
                        size="icon"
                        variant="ghost"
                        className="h-8 w-8 text-danger hover:bg-danger-bg hover:text-danger"
                        onClick={() => handleRemove(a.team_id)}
                        disabled={removing === a.team_id}
                        aria-label={`${name} 접근 제거`}
                      >
                        <Trash2 className="h-4 w-4" />
                      </Button>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        )}

        <form onSubmit={handleAdd} className="flex flex-wrap items-end gap-3 border-t border-line-soft bg-muted/50 px-5 py-4 dark:border-border">
          <div className="flex min-w-[220px] flex-col gap-1.5">
            <label htmlFor="prj-team-add" className="text-[13px] font-medium">팀 추가</label>
            <select
              id="prj-team-add"
              value={newTeamId}
              onChange={(e) => setNewTeamId(e.target.value)}
              className="h-10 rounded-lg border border-input bg-card px-3 text-sm"
            >
              <option value="">팀 선택</option>
              {available.map((t) => (
                <option key={t.id} value={t.id}>{t.name}</option>
              ))}
            </select>
          </div>
          <Button type="submit" disabled={adding || !newTeamId}>
            {adding ? '추가 중...' : '추가'}
          </Button>
          <p className="basis-full text-xs text-muted-foreground">
            팀 접근은 프로젝트에 들어올 수 있는지만 정합니다. 멤버마다 read · plan · write · admin 은{' '}
            <Link to="/settings?tab=teams" className="text-[#1E47C2] hover:text-foreground dark:text-info">사용자 · 팀 &gt; 팀</Link>
            에서 줍니다.
          </p>
        </form>
        {error && <p role="alert" className="border-t border-line-soft px-5 py-3 text-sm text-danger dark:border-border">{error}</p>}
      </section>

      <section aria-labelledby="prj-matrix" className="overflow-hidden rounded-card border bg-card">
        <div className="flex flex-col gap-1 px-5 py-4">
          <h2 id="prj-matrix" className="text-base font-semibold">권한 레벨이 허용하는 일</h2>
          <p className="text-[13px] text-muted-foreground">
            실제 권한은 멤버의 레벨과 전역 역할 중 낮은 쪽입니다. viewer 는 보기까지, operator 는 Apply 까지 할 수 있습니다.
          </p>
        </div>
        <div className="relative overflow-x-auto">
          <table className="w-full min-w-[520px] border-collapse text-[13px]">
            <thead>
              <tr className="bg-muted text-left text-xs text-muted-foreground">
                <th scope="col" className="px-5 py-2.5 font-medium">할 수 있는 일</th>
                {['read', 'plan', 'write', 'admin'].map((level) => (
                  <th key={level} scope="col" className="px-3 py-2.5 text-center font-mono font-medium">{level}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {LEVEL_MATRIX.map((row) => (
                <tr key={row.label} className="border-t border-line-soft dark:border-border">
                  <th scope="row" className="px-5 py-2.5 text-left font-normal">{row.label}</th>
                  {row.levels.map((allowed, i) => (
                    <td key={i} className={`px-3 py-2.5 text-center ${allowed ? 'text-success' : 'text-muted-foreground'}`}>
                      {allowed ? '✓' : '—'}
                      <span className="sr-only">{allowed ? '가능' : '불가'}</span>
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  )
}
