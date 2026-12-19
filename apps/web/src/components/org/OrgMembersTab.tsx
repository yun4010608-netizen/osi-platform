import { Link } from 'react-router-dom'
import { useState, type FormEvent } from 'react'
import { Plus, AlertCircle, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle,
} from '@/components/ui/dialog'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useOrgMembers } from '@/hooks/useOrganization'
import { useToast } from '@/hooks/use-toast'
import { cn } from '@/lib/utils'
import { orgApi } from '@/services/org-api'
import type { OrgMember } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

type OrgRole = 'owner' | 'admin' | 'member'
const ROLES: OrgRole[] = ['owner', 'admin', 'member']

const ROLE_TONE: Record<string, string> = {
  owner: 'bg-foreground text-background',
  admin: 'bg-info-bg text-info',
  member: 'bg-secondary text-ink-2 dark:text-muted-foreground',
}

function initials(name: string): string {
  const parts = name.split(/[\s._-]+/).filter(Boolean)
  return (parts.length > 1 ? parts[0][0] + parts[1][0] : name.slice(0, 2)).toUpperCase()
}

/** 조직 멤버: 표 · 초대 · 역할 · 제거 (바꾸기는 관리자만, 서버도 관리자만 허용한다) */
export function OrgMembersTab() {
  const { hasPermission } = useOsiAuth()
  const { members, loading, error, refetch } = useOrgMembers()
  const { toast } = useToast()
  const canManage = hasPermission('org:manage_members')

  const [inviteOpen, setInviteOpen] = useState(false)
  const [inviteEmail, setInviteEmail] = useState('')
  const [inviteRole, setInviteRole] = useState<'admin' | 'member'>('member')
  const [inviting, setInviting] = useState(false)
  const [inviteError, setInviteError] = useState<string | null>(null)
  const [removeTarget, setRemoveTarget] = useState<OrgMember | null>(null)
  const [removing, setRemoving] = useState(false)
  const [changing, setChanging] = useState<string | null>(null)

  const handleInvite = async (e: FormEvent) => {
    e.preventDefault()
    setInviting(true)
    setInviteError(null)
    try {
      await orgApi.inviteMember({ email: inviteEmail, org_role: inviteRole })
      toast({ title: '멤버 초대가 완료되었습니다.' })
      setInviteOpen(false)
      setInviteEmail('')
      setInviteRole('member')
      refetch()
    } catch (err: unknown) {
      setInviteError(getApiErrorMessage(err, '멤버를 초대할 수 없습니다.'))
    } finally {
      setInviting(false)
    }
  }

  const handleRoleChange = async (member: OrgMember, role: OrgRole) => {
    if (role === member.org_role) return
    setChanging(member.username)
    try {
      await orgApi.updateMemberRole(member.user_id || member.username, role)
      toast({ title: `${member.name || member.username}의 역할을 ${role} 로 바꿨습니다.` })
      refetch()
    } catch (err: unknown) {
      toast({
        title: '역할 변경 실패',
        description: getApiErrorMessage(err, '역할을 변경할 수 없습니다.'),
        variant: 'destructive',
      })
    } finally {
      setChanging(null)
    }
  }

  const handleRemove = async () => {
    if (!removeTarget) return
    setRemoving(true)
    try {
      await orgApi.removeMember(removeTarget.user_id || removeTarget.username)
      toast({ title: `${removeTarget.name || removeTarget.username}을(를) 조직에서 뺐습니다.` })
      setRemoveTarget(null)
      refetch()
    } catch (err: unknown) {
      toast({
        title: '제거 실패',
        description: getApiErrorMessage(err, '멤버를 제거할 수 없습니다.'),
        variant: 'destructive',
      })
    } finally {
      setRemoving(false)
    }
  }

  if (loading) {
    return (
      <div className="space-y-3">
        {Array.from({ length: 5 }).map((_, i) => (
          <Skeleton key={i} className="h-12 w-full" />
        ))}
      </div>
    )
  }

  if (error) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-12 text-muted-foreground">
        <AlertCircle className="h-8 w-8" />
        <p className="text-sm">{error}</p>
      </div>
    )
  }

  return (
    <section aria-labelledby="org-members-h" className="overflow-hidden rounded-card border bg-card">
      <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
        <div className="flex flex-col gap-0.5">
          <h2 id="org-members-h" className="text-base font-semibold">{`멤버 ${members.length}`}</h2>
          <span className="text-xs text-muted-foreground">
            {canManage ? '조직 역할(owner · admin · member)을 정합니다' : '멤버 초대 · 역할 변경 · 제거는 관리자만 할 수 있습니다'}
          </span>
          {/* 이 목록은 권한을 정하지 않는다 (서버의 권한 판단은 사용자 역할과 팀만 본다) */}
          <span className="text-xs text-muted-foreground">
            권한은 이 목록이 아니라 <Link to="/settings?tab=users" className="text-foreground underline underline-offset-2">사용자 · 팀</Link>의 역할
            (administrator · operator · viewer)과 팀 권한으로 정해집니다.
          </span>
        </div>
        {canManage && (
          <Button size="sm" onClick={() => { setInviteError(null); setInviteOpen(true) }}>
            <Plus className="h-4 w-4" strokeWidth={2} />
            멤버 초대
          </Button>
        )}
      </div>

      {members.length === 0 ? (
        <p className="border-t border-line-soft px-5 py-10 text-center text-sm text-muted-foreground dark:border-border">
          멤버가 없습니다.
        </p>
      ) : (
        <div className="relative overflow-x-auto">
          <table className="w-full min-w-[620px] border-collapse text-[13px]">
            <thead>
              <tr className="bg-muted text-left text-xs text-muted-foreground">
                <th scope="col" className="px-5 py-2.5 font-medium">멤버</th>
                <th scope="col" className="px-3 py-2.5 font-medium">조직 역할</th>
                {canManage && <th scope="col" className="px-5 py-2.5 font-medium"><span className="sr-only">작업</span></th>}
              </tr>
            </thead>
            <tbody>
              {members.map((m) => {
                const display = m.name || m.username
                return (
                  <tr key={m.username} className="border-t border-line-soft dark:border-border">
                    <td className="px-5 py-3">
                      <span className="flex items-center gap-2.5">
                        <span aria-hidden="true" className="flex h-8 w-8 flex-none items-center justify-center rounded-full bg-secondary text-xs font-semibold">
                          {initials(display)}
                        </span>
                        <span className="flex min-w-0 flex-col">
                          <span className="truncate font-semibold">{display}</span>
                          <span className="truncate text-xs text-muted-foreground">
                            <span className="font-mono">{m.username}</span>
                            {m.email ? ` · ${m.email}` : ''}
                          </span>
                        </span>
                      </span>
                    </td>
                    <td className="px-3 py-3">
                      {canManage ? (
                        <select
                          aria-label={`${display} 조직 역할`}
                          value={m.org_role}
                          disabled={changing === m.username}
                          onChange={(e) => handleRoleChange(m, e.target.value as OrgRole)}
                          className="h-8 rounded-lg border border-input bg-card px-2 font-mono text-xs"
                        >
                          {ROLES.map((r) => (
                            <option key={r} value={r}>{r}</option>
                          ))}
                        </select>
                      ) : (
                        <span className={cn('rounded px-2 py-0.5 font-mono text-xs', ROLE_TONE[m.org_role] ?? ROLE_TONE.member)}>
                          {m.org_role}
                        </span>
                      )}
                    </td>
                    {canManage && (
                      <td className="px-5 py-3 text-right">
                        <Button
                          size="sm"
                          variant="ghost"
                          className="text-danger hover:bg-danger-bg hover:text-danger"
                          onClick={() => setRemoveTarget(m)}
                          aria-label={`${display} 조직에서 빼기`}
                        >
                          제거
                        </Button>
                      </td>
                    )}
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      <Dialog open={inviteOpen} onOpenChange={(v) => !inviting && setInviteOpen(v)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>멤버 초대</DialogTitle>
            <DialogDescription>플랫폼에 이미 있는 사용자를 이메일로 찾아 조직에 넣습니다.</DialogDescription>
          </DialogHeader>
          <form onSubmit={handleInvite} className="flex flex-col gap-3.5">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="invite-email">이메일</Label>
              <Input
                id="invite-email"
                type="email"
                value={inviteEmail}
                onChange={(e) => setInviteEmail(e.target.value)}
                placeholder="user@example.com"
                disabled={inviting}
                required
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="invite-role">역할</Label>
              <select
                id="invite-role"
                value={inviteRole}
                onChange={(e) => setInviteRole(e.target.value as 'admin' | 'member')}
                className="h-10 rounded-lg border border-input bg-card px-3 text-sm"
              >
                <option value="member">member</option>
                <option value="admin">admin</option>
              </select>
            </div>
            {inviteError && <p role="alert" className="text-sm text-danger">{inviteError}</p>}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setInviteOpen(false)} disabled={inviting}>
                취소
              </Button>
              <Button type="submit" disabled={inviting || !inviteEmail}>
                {inviting && <Loader2 className="h-4 w-4 animate-spin" />}
                초대
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Dialog open={!!removeTarget} onOpenChange={(v) => !v && !removing && setRemoveTarget(null)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>멤버 제거</DialogTitle>
            <DialogDescription>
              <strong>{removeTarget?.name || removeTarget?.username}</strong> 을(를) 조직에서 뺍니다. 계정은 지워지지 않습니다.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setRemoveTarget(null)} disabled={removing}>취소</Button>
            <Button variant="destructive" onClick={handleRemove} disabled={removing}>
              {removing ? '제거 중...' : '제거'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  )
}
