import { useState } from 'react'
import { Plus, AlertCircle, Users, FolderOpen, ChevronRight } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from '@/components/ui/table'
import { useTeams } from '@/hooks/useTeams'
import { CreateTeamDialog } from './CreateTeamDialog'
import { TeamDetailDialog } from './TeamDetailDialog'

interface TeamsTabProps {
  /**
   * 조직 관리자 여부. 조직 관리자만 "팀 생성" 액션을 볼 수 있다 (Req 14.1).
   * 팀 관리자는 서버가 스코프한 관리 대상 팀만 보는 축소 뷰를 받는다 (Req 14.2).
   */
  isOrgAdmin?: boolean
  /**
   * 팀 관리 권한 여부 (조직 관리자 또는 팀 관리자). true이면 팀 상세에서
   * 멤버의 team_role 변경 등 관리 컨트롤을 노출한다 (Req 13.2).
   */
  canManage?: boolean
}

/** 팀 관리 탭 */
export function TeamsTab({ isOrgAdmin = false, canManage = false }: TeamsTabProps) {
  const { teams, loading, error, refetch } = useTeams()
  const [createOpen, setCreateOpen] = useState(false)
  const [detailTeamId, setDetailTeamId] = useState<string | null>(null)

  return (
    <section aria-labelledby="teams-h" className="overflow-hidden rounded-card border bg-card">
      <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
        <div className="flex flex-col gap-0.5">
          <h2 id="teams-h" className="text-base font-semibold">
            {!loading && !error ? `팀 ${teams.length}` : '팀'}
          </h2>
          <span className="text-xs text-muted-foreground">
            {isOrgAdmin ? '팀을 눌러 멤버와 멤버별 권한 레벨을 관리합니다' : '내가 관리하는 팀만 보입니다'}
          </span>
        </div>
        {isOrgAdmin && (
          <Button size="sm" onClick={() => setCreateOpen(true)}>
            <Plus className="h-4 w-4" strokeWidth={2} />
            팀 생성
          </Button>
        )}
      </div>

      {loading ? (
        <TeamsTableSkeleton />
      ) : error ? (
        <div className="flex flex-col items-center justify-center gap-2 py-12 text-muted-foreground">
          <AlertCircle className="h-8 w-8" />
          <p className="text-sm">{error}</p>
        </div>
      ) : teams.length === 0 ? (
        <div className="flex items-center justify-center py-12 text-sm text-muted-foreground">
          등록된 팀이 없습니다.
        </div>
      ) : (
        <div className="border-t border-line-soft dark:border-border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>팀 이름</TableHead>
                <TableHead>설명</TableHead>
                <TableHead className="text-right">멤버 수</TableHead>
                <TableHead className="text-right">프로젝트 수</TableHead>
                <TableHead className="w-12">
                  <span className="sr-only">작업</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {teams.map(team => (
                <TableRow
                  key={team.id}
                  className="cursor-pointer"
                  onClick={() => setDetailTeamId(team.id)}
                >
                  <TableCell className="font-medium">{team.name}</TableCell>
                  <TableCell className="max-w-xs truncate text-muted-foreground">
                    {team.description || '-'}
                  </TableCell>
                  <TableCell className="text-right">
                    <span className="inline-flex items-center justify-end gap-1">
                      <Users className="h-4 w-4 text-muted-foreground" />
                      {team.members.length}
                    </span>
                  </TableCell>
                  <TableCell className="text-right">
                    <span className="inline-flex items-center justify-end gap-1">
                      <FolderOpen className="h-4 w-4 text-muted-foreground" />
                      {team.project_count}
                    </span>
                  </TableCell>
                  <TableCell className="text-right">
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={`${team.name} 팀 상세 보기`}
                      onClick={e => {
                        e.stopPropagation()
                        setDetailTeamId(team.id)
                      }}
                    >
                      <ChevronRight className="h-4 w-4" />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <CreateTeamDialog open={createOpen} onClose={() => setCreateOpen(false)} onCreated={refetch} />
      <TeamDetailDialog
        open={!!detailTeamId}
        onClose={() => setDetailTeamId(null)}
        teamId={detailTeamId}
        onUpdated={refetch}
        canManage={canManage}
      />
    </section>
  )
}

/** 팀 테이블 로딩 스켈레톤 */
function TeamsTableSkeleton() {
  return (
    <div className="border-t border-line-soft dark:border-border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>팀 이름</TableHead>
            <TableHead>설명</TableHead>
            <TableHead className="text-right">멤버 수</TableHead>
            <TableHead className="text-right">프로젝트 수</TableHead>
            <TableHead className="w-12">
              <span className="sr-only">작업</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {Array.from({ length: 5 }).map((_, i) => (
            <TableRow key={i}>
              <TableCell>
                <Skeleton className="h-4 w-24" />
              </TableCell>
              <TableCell>
                <Skeleton className="h-4 w-40" />
              </TableCell>
              <TableCell className="text-right">
                <Skeleton className="ml-auto h-4 w-8" />
              </TableCell>
              <TableCell className="text-right">
                <Skeleton className="ml-auto h-4 w-8" />
              </TableCell>
              <TableCell>
                <Skeleton className="h-8 w-8" />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}
