import { useCallback, useEffect, useState } from 'react'
import { FolderPlus, ShieldCheck, Trash2, UserPlus } from 'lucide-react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '@/components/ui/select'
import {
  Tabs, TabsList, TabsTrigger, TabsContent,
} from '@/components/ui/tabs'
import { ConfirmDialog } from '@/components/osi/ConfirmDialog'
import { teamApi } from '@/services/team-api'
import { projectApi } from '@/services/project-api'
import type { Team, TeamRole, Project, PermissionLevel } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

/** per-user 권한 레벨 라벨 (tier 2). */
const PERMISSION_LEVEL_LABEL: Record<PermissionLevel, string> = {
  read: '읽기 (read)',
  plan: '플랜 (plan)',
  write: '쓰기 (write)',
  admin: '관리 (admin)',
}
const PERMISSION_LEVELS: PermissionLevel[] = ['read', 'plan', 'write', 'admin']

/** 팀 게이트 부여 시 사용하는 기본 access_level.
 * 팀 게이트는 boolean 접근 가능성 체크이며 access_level 은 인가 결정에서
 * 무시된다(레거시 호환용). 스키마 검증을 위해 유효한 값을 보낸다. */
const GATE_ACCESS_LEVEL = 'read'

interface TeamDetailDialogProps {
  open: boolean
  onClose: () => void
  teamId: string | null
  onUpdated: () => void
  /**
   * 관리 권한 여부 (소유자/팀 관리자/조직 관리자). true일 때만 team_role 변경 등
   * 변경 컨트롤을 노출한다 (Req 13.2). 서버가 실제 인가의 진실의 원천이다.
   */
  canManage?: boolean
}

const TEAM_ROLE_LABEL: Record<TeamRole, string> = {
  admin: '팀 관리자',
  member: '멤버',
}

/** 팀 상세 다이얼로그 */
export function TeamDetailDialog({ open, onClose, teamId, onUpdated, canManage = false }: TeamDetailDialogProps) {
  const [team, setTeam] = useState<Team | null>(null)
  const [loading, setLoading] = useState(false)
  const [newMember, setNewMember] = useState('')
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<string | null>(null)
  const [savingRole, setSavingRole] = useState<string | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [error, setError] = useState<string | null>(null)

  // 프로젝트(팀 게이트) 관리 상태
  const [projects, setProjects] = useState<Project[]>([])
  const [assignedProjectIds, setAssignedProjectIds] = useState<Set<string>>(new Set())
  const [projectsLoading, setProjectsLoading] = useState(false)
  const [selectedProjectId, setSelectedProjectId] = useState('')
  const [assigningProject, setAssigningProject] = useState(false)
  const [removingProjectId, setRemovingProjectId] = useState<string | null>(null)

  // per-user 권한(tier 2) 관리 상태 (선택한 게이트 프로젝트 범위)
  const [permProjectId, setPermProjectId] = useState('')
  const [userLevels, setUserLevels] = useState<Record<string, PermissionLevel>>({})
  const [userAccessLoading, setUserAccessLoading] = useState(false)
  const [savingLevelUser, setSavingLevelUser] = useState<string | null>(null)

  const fetchTeam = useCallback(async () => {
    if (!teamId) return
    setLoading(true)
    try {
      const { data } = await teamApi.get(teamId)
      setTeam(data)
    } catch {
      setTeam(null)
    } finally {
      setLoading(false)
    }
  }, [teamId])

  /**
   * 전체 프로젝트 목록과, 그중 이 팀에 게이트가 부여된 프로젝트 집합을 로드한다.
   * 팀→프로젝트 역방향 엔드포인트가 없으므로 각 프로젝트의 team-access 를
   * 병렬 조회하여 이 팀이 포함된 프로젝트를 계산한다.
   */
  const fetchProjects = useCallback(async () => {
    if (!teamId) return
    setProjectsLoading(true)
    try {
      const { data } = await projectApi.list()
      const all = data.items ?? []
      setProjects(all)
      const results = await Promise.all(
        all.map(p =>
          projectApi
            .listTeams(p.id)
            .then(r => ({ id: p.id, assigned: r.data.items.some(t => t.team_id === teamId) }))
            .catch(() => ({ id: p.id, assigned: false }))
        )
      )
      setAssignedProjectIds(new Set(results.filter(r => r.assigned).map(r => r.id)))
    } catch {
      setProjects([])
      setAssignedProjectIds(new Set())
    } finally {
      setProjectsLoading(false)
    }
  }, [teamId])

  useEffect(() => {
    if (open && teamId) {
      fetchTeam()
      fetchProjects()
    }
  }, [open, teamId, fetchTeam, fetchProjects])

  async function handleAssignProject() {
    if (!teamId || !selectedProjectId) return
    setAssigningProject(true)
    setError(null)
    try {
      await projectApi.assignTeam(selectedProjectId, teamId, GATE_ACCESS_LEVEL)
      setSelectedProjectId('')
      await Promise.all([fetchProjects(), fetchTeam()])
      onUpdated()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '프로젝트 추가에 실패했습니다.'))
    } finally {
      setAssigningProject(false)
    }
  }

  async function handleRemoveProject(projectId: string) {
    if (!teamId) return
    setRemovingProjectId(projectId)
    setError(null)
    try {
      await projectApi.removeTeam(projectId, teamId)
      await Promise.all([fetchProjects(), fetchTeam()])
      // 게이트가 해제된 프로젝트가 per-user 관리 대상이면 선택 해제
      if (permProjectId === projectId) {
        setPermProjectId('')
        setUserLevels({})
      }
      onUpdated()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '프로젝트 제거에 실패했습니다.'))
    } finally {
      setRemovingProjectId(null)
    }
  }

  /** 선택한 프로젝트의 per-user 권한 목록을 로드해 username→level 맵으로 만든다. */
  const fetchUserAccess = useCallback(async (projectId: string) => {
    if (!projectId) {
      setUserLevels({})
      return
    }
    setUserAccessLoading(true)
    try {
      const { data } = await projectApi.listUserAccess(projectId)
      const map: Record<string, PermissionLevel> = {}
      for (const item of data.items) map[item.username] = item.permission_level
      setUserLevels(map)
    } catch {
      setUserLevels({})
    } finally {
      setUserAccessLoading(false)
    }
  }, [])

  useEffect(() => {
    if (open && permProjectId) fetchUserAccess(permProjectId)
  }, [open, permProjectId, fetchUserAccess])

  /**
   * 멤버의 per-user 권한 레벨을 설정한다.
   * 기존 기록이 있으면 PATCH, 없으면 POST(grant). 기본값(read)과 동일하게 두려면
   * 명시 기록을 삭제(revoke)한다.
   */
  async function handleSetUserLevel(username: string, level: PermissionLevel) {
    if (!permProjectId) return
    setSavingLevelUser(username)
    setError(null)
    const hadRecord = username in userLevels
    try {
      await (hadRecord
        ? projectApi.updateUserAccess(permProjectId, username, level)
        : projectApi.grantUserAccess(permProjectId, username, level))
      await fetchUserAccess(permProjectId)
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, 'per-user 권한 변경에 실패했습니다.'))
    } finally {
      setSavingLevelUser(null)
    }
  }

  async function handleAddMember() {
    if (!teamId || !newMember.trim()) return
    setAdding(true)
    setError(null)
    try {
      await teamApi.addMember(teamId, newMember.trim())
      setNewMember('')
      await fetchTeam()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '멤버 추가에 실패했습니다.'))
    } finally {
      setAdding(false)
    }
  }

  async function handleRemoveMember(username: string) {
    if (!teamId) return
    setRemoving(username)
    setError(null)
    try {
      await teamApi.removeMember(teamId, username)
      await fetchTeam()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '멤버 제거에 실패했습니다.'))
    } finally {
      setRemoving(null)
    }
  }

  async function handleRoleChange(username: string, teamRole: TeamRole) {
    if (!teamId) return
    setSavingRole(username)
    setError(null)
    try {
      await teamApi.setMemberRole(teamId, username, teamRole)
      await fetchTeam()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '팀 역할 변경에 실패했습니다.'))
    } finally {
      setSavingRole(null)
    }
  }

  async function handleDeleteTeam() {
    if (!teamId) return
    setDeleting(true)
    setError(null)
    try {
      await teamApi.delete(teamId)
      onUpdated()
      onClose()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '팀 삭제에 실패했습니다.'))
    } finally {
      setConfirmDelete(false)
      setDeleting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={v => { if (!v) onClose() }}>
      <DialogContent className="flex max-h-[85vh] max-w-lg flex-col">
        <DialogHeader className="shrink-0">
          <DialogTitle>{team?.name ?? '팀 상세'}</DialogTitle>
          <DialogDescription>{team?.description}</DialogDescription>
        </DialogHeader>

        {loading ? (
          <div className="space-y-3">
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
          </div>
        ) : team ? (
          <Tabs defaultValue="members" className="flex min-h-0 flex-1 flex-col">
            <TabsList className="shrink-0">
              <TabsTrigger value="members">멤버</TabsTrigger>
              <TabsTrigger value="projects">프로젝트</TabsTrigger>
              <TabsTrigger value="permissions">멤버별 권한</TabsTrigger>
            </TabsList>

            <TabsContent
              value="members"
              className="-mr-2 min-h-0 flex-1 space-y-4 overflow-y-auto pr-2"
            >
            {/* 멤버 추가 */}
            <div className="flex gap-2">
              <Input
                value={newMember}
                onChange={e => setNewMember(e.target.value)}
                placeholder="사용자명 입력"
                className="flex-1"
              />
              <Button
                size="sm"
                aria-label="멤버 추가"
                onClick={handleAddMember}
                disabled={adding || !newMember.trim()}
              >
                <UserPlus className="mr-1 h-4 w-4" />
                {adding ? '추가 중...' : '추가'}
              </Button>
            </div>

            {/* 멤버 목록 */}
            {team.members.length === 0 ? (
              <p className="text-sm text-muted-foreground">멤버가 없습니다.</p>
            ) : (
              <div className="space-y-2">
                {team.members.map(m => (
                  <div key={m.username} className="flex items-center justify-between rounded-md border px-3 py-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <span className="truncate text-sm font-medium">{m.name || m.username}</span>
                      <span className="truncate text-xs text-muted-foreground">({m.email || m.username})</span>
                      <Badge variant="secondary" className="text-xs">{m.role}</Badge>
                      {m.team_role === 'admin' && (
                        <Badge
                          className="shrink-0 gap-1 whitespace-nowrap text-xs"
                          aria-label="팀 관리자"
                        >
                          <ShieldCheck className="h-3 w-3 shrink-0" />
                          {TEAM_ROLE_LABEL.admin}
                        </Badge>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      {canManage && (
                        <Select
                          value={m.team_role}
                          onValueChange={v => handleRoleChange(m.username, v as TeamRole)}
                          disabled={savingRole === m.username}
                        >
                          <SelectTrigger
                            className="h-8 w-28"
                            aria-label={`${m.username} 팀 역할`}
                          >
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="admin">{TEAM_ROLE_LABEL.admin}</SelectItem>
                            <SelectItem value="member">{TEAM_ROLE_LABEL.member}</SelectItem>
                          </SelectContent>
                        </Select>
                      )}
                      <Button
                        size="icon"
                        variant="ghost"
                        className="h-8 w-8 text-destructive"
                        aria-label={`${m.username} 멤버 제거`}
                        onClick={() => handleRemoveMember(m.username)}
                        disabled={removing === m.username}
                      >
                        <Trash2 className="h-4 w-4" />
                      </Button>
                    </div>
                  </div>
                ))}
              </div>
            )}

            </TabsContent>

            <TabsContent
              value="projects"
              className="-mr-2 min-h-0 flex-1 space-y-2 overflow-y-auto pr-2"
            >
              <p className="text-xs text-muted-foreground">
                이 팀에 접근 권한을 부여할 프로젝트입니다. 팀 게이트가 있어야 팀
                멤버가 해당 프로젝트에 접근할 수 있습니다.
              </p>

              {canManage && (
                <div className="flex gap-2">
                  <Select
                    value={selectedProjectId}
                    onValueChange={setSelectedProjectId}
                    disabled={projectsLoading || assigningProject}
                  >
                    <SelectTrigger className="flex-1" aria-label="추가할 프로젝트 선택">
                      <SelectValue
                        placeholder={projectsLoading ? '프로젝트 불러오는 중...' : '프로젝트 선택'}
                      />
                    </SelectTrigger>
                    <SelectContent>
                      {projects.filter(p => !assignedProjectIds.has(p.id)).length === 0 ? (
                        <div className="px-2 py-1.5 text-sm text-muted-foreground">
                          추가할 프로젝트가 없습니다.
                        </div>
                      ) : (
                        projects
                          .filter(p => !assignedProjectIds.has(p.id))
                          .map(p => (
                            <SelectItem key={p.id} value={p.id}>
                              {p.name}
                            </SelectItem>
                          ))
                      )}
                    </SelectContent>
                  </Select>
                  <Button
                    size="sm"
                    aria-label="프로젝트 추가"
                    onClick={handleAssignProject}
                    disabled={!selectedProjectId || assigningProject}
                  >
                    <FolderPlus className="mr-1 h-4 w-4" />
                    {assigningProject ? '추가 중...' : '추가'}
                  </Button>
                </div>
              )}

              {projectsLoading ? (
                <Skeleton className="h-8 w-full" />
              ) : assignedProjectIds.size === 0 ? (
                <p className="text-sm text-muted-foreground">할당된 프로젝트가 없습니다.</p>
              ) : (
                <div className="space-y-2">
                  {projects
                    .filter(p => assignedProjectIds.has(p.id))
                    .map(p => (
                      <div
                        key={p.id}
                        className="flex items-center justify-between rounded-md border px-3 py-2"
                      >
                        <span className="truncate text-sm font-medium">{p.name}</span>
                        {canManage && (
                          <Button
                            size="icon"
                            variant="ghost"
                            className="h-8 w-8 text-destructive"
                            aria-label={`${p.name} 프로젝트 게이트 제거`}
                            onClick={() => handleRemoveProject(p.id)}
                            disabled={removingProjectId === p.id}
                          >
                            <Trash2 className="h-4 w-4" />
                          </Button>
                        )}
                      </div>
                    ))}
                </div>
              )}
            </TabsContent>

            <TabsContent
              value="permissions"
              className="-mr-2 min-h-0 flex-1 space-y-2 overflow-y-auto pr-2"
            >
              {assignedProjectIds.size === 0 && (
                <p className="text-sm text-muted-foreground">
                  먼저 &apos;프로젝트&apos; 탭에서 팀 게이트를 추가하세요.
                </p>
              )}
              {assignedProjectIds.size > 0 && (
                <div className="space-y-2">
                <p className="text-xs text-muted-foreground">
                  팀 게이트가 열려 있어도 각 멤버의 개별 권한(read/plan/write/admin)이
                  실제 수행 가능한 작업을 결정합니다. plan·apply에는 write 이상이
                  필요합니다. 기록이 없으면 기본 read입니다.
                </p>

                <Select value={permProjectId} onValueChange={setPermProjectId}>
                  <SelectTrigger aria-label="권한 관리할 프로젝트 선택">
                    <SelectValue placeholder="프로젝트 선택 (권한 관리)" />
                  </SelectTrigger>
                  <SelectContent>
                    {projects
                      .filter(p => assignedProjectIds.has(p.id))
                      .map(p => (
                        <SelectItem key={p.id} value={p.id}>
                          {p.name}
                        </SelectItem>
                      ))}
                  </SelectContent>
                </Select>

                {permProjectId &&
                  (userAccessLoading ? (
                    <Skeleton className="h-8 w-full" />
                  ) : (
                    <div className="space-y-2">
                      {team.members.map(m => (
                        <div
                          key={m.username}
                          className="flex items-center justify-between rounded-md border px-3 py-2"
                        >
                          <span className="min-w-0 truncate text-sm">
                            {m.name || m.username}
                          </span>
                          <Select
                            value={userLevels[m.username] ?? 'read'}
                            onValueChange={v =>
                              handleSetUserLevel(m.username, v as PermissionLevel)
                            }
                            disabled={!canManage || savingLevelUser === m.username}
                          >
                            <SelectTrigger
                              className="h-8 w-40 shrink-0"
                              aria-label={`${m.username} 권한 레벨`}
                            >
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              {PERMISSION_LEVELS.map(level => (
                                <SelectItem key={level} value={level}>
                                  {PERMISSION_LEVEL_LABEL[level]}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                        </div>
                      ))}
                    </div>
                  ))}
              </div>
            )}
            </TabsContent>

            {error && (
              <p className="mt-2 shrink-0 text-sm text-destructive">{error}</p>
            )}
          </Tabs>
        ) : null}

        <DialogFooter className="shrink-0">
          <Button variant="destructive" onClick={() => setConfirmDelete(true)} disabled={deleting}>
            {deleting ? '삭제 중...' : '팀 삭제'}
          </Button>
          <Button variant="outline" onClick={onClose}>닫기</Button>
        </DialogFooter>
      </DialogContent>
      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title="팀을 삭제합니다"
        destructive
        busy={deleting}
        confirmLabel="팀 삭제"
        onConfirm={handleDeleteTeam}
        description={`${team?.name ?? '이 팀'} 을 지우면 이 팀으로 받은 프로젝트·워크스페이스 권한이 함께 사라집니다.`}
      />
    </Dialog>
  )
}
