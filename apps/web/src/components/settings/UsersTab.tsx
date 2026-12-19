import { useMemo, useState } from 'react'
import { Plus, Search, AlertCircle } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useUsers } from '@/hooks/useUsers'
import { formatRelativeTime } from '@/lib/format'
import { cn } from '@/lib/utils'
import { InviteUserDialog } from './InviteUserDialog'
import { EditUserDialog } from './EditUserDialog'
import { DeleteUserDialog } from './DeleteUserDialog'
import { OTPStatusBadge } from './OTPStatusBadge'
import { OTPManageDialog } from './OTPManageDialog'
import type { OsiRole, UserListItem } from '@/types'

/** 전역 역할은 권한의 상한이다 (프로젝트 권한은 팀 접근 · 멤버 레벨로 나눠 준다) */
const ROLES: { role: OsiRole; summary: string }[] = [
  { role: 'administrator', summary: '조직 설정, 인증, 연동, 모든 프로젝트 관리' },
  { role: 'operator', summary: '받은 레벨 안에서 Plan · Apply' },
  { role: 'viewer', summary: '보기만 가능 · 감사 담당자용' },
]

function initials(name: string): string {
  const parts = name.split(/[\s._-]+/).filter(Boolean)
  return (parts.length > 1 ? parts[0][0] + parts[1][0] : name.slice(0, 2)).toUpperCase()
}

/** 사용자 관리: 역할 안내 · 검색 · 사용자 표 */
export function UsersTab() {
  const { users, loading, error, refetch } = useUsers()
  const [inviteOpen, setInviteOpen] = useState(false)
  const [editUser, setEditUser] = useState<UserListItem | null>(null)
  const [deleteUser, setDeleteUser] = useState<UserListItem | null>(null)
  const [otpManageUser, setOtpManageUser] = useState<UserListItem | null>(null)
  const [search, setSearch] = useState('')

  const shown = useMemo(() => {
    const q = search.trim().toLowerCase()
    if (!q) return users
    return users.filter(
      (u) => u.username.toLowerCase().includes(q) || u.name?.toLowerCase().includes(q) || u.email?.toLowerCase().includes(q),
    )
  }, [users, search])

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
    <div className="flex flex-col gap-5">
      <div className="grid gap-2 md:grid-cols-3">
        {ROLES.map((r) => (
          <div key={r.role} className="flex flex-col gap-1 rounded-inner border bg-card px-4 py-3">
            <span className="font-mono text-[13px] font-semibold">{r.role}</span>
            <span className="text-xs text-muted-foreground">{r.summary}</span>
          </div>
        ))}
      </div>

      <section aria-labelledby="users-h" className="overflow-hidden rounded-card border bg-card">
        <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
          <h2 id="users-h" className="text-base font-semibold">
            사용자 <span className="font-medium text-muted-foreground">{users.length}</span>
          </h2>
          <div className="flex flex-wrap items-center gap-2">
            <label className="flex h-9 min-w-[220px] items-center gap-2 rounded-lg border border-input bg-card px-3 text-muted-foreground">
              <Search className="h-4 w-4" strokeWidth={1.8} aria-hidden="true" />
              <input
                type="search"
                aria-label="이름, 이메일로 찾기"
                placeholder="이름, 이메일로 찾기"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                className="min-w-0 flex-1 border-0 bg-transparent text-[13px] text-foreground outline-none placeholder:text-muted-foreground"
              />
            </label>
            <Button size="sm" onClick={() => setInviteOpen(true)}>
              <Plus className="h-4 w-4" strokeWidth={2} />
              사용자 초대
            </Button>
          </div>
        </div>

        {users.length === 0 ? (
          <p className="border-t border-line-soft px-5 py-10 text-center text-sm text-muted-foreground dark:border-border">
            등록된 사용자가 없습니다.
          </p>
        ) : (
          <div className="relative overflow-x-auto">
            <table className="w-full min-w-[820px] border-collapse text-[13px]">
              <thead>
                <tr className="bg-muted text-left text-xs text-muted-foreground">
                  <th scope="col" className="px-5 py-2.5 font-medium">사용자</th>
                  <th scope="col" className="px-3 py-2.5 font-medium">전역 역할</th>
                  <th scope="col" className="px-3 py-2.5 font-medium">상태</th>
                  <th scope="col" className="px-3 py-2.5 font-medium">2단계 인증</th>
                  <th scope="col" className="px-3 py-2.5 font-medium">마지막 로그인</th>
                  <th scope="col" className="px-5 py-2.5 font-medium"><span className="sr-only">작업</span></th>
                </tr>
              </thead>
              <tbody>
                {shown.map((user) => {
                  const display = user.name || user.username
                  return (
                    <tr key={user.username} className="border-t border-line-soft hover:bg-muted/60 dark:border-border">
                      <td className="px-5 py-3">
                        <span className="flex items-center gap-2.5">
                          <span
                            aria-hidden="true"
                            className="flex h-8 w-8 flex-none items-center justify-center rounded-full bg-secondary text-xs font-semibold"
                          >
                            {initials(display)}
                          </span>
                          <span className="flex min-w-0 flex-col">
                            <span className="truncate font-semibold">{display}</span>
                            <span className="truncate text-xs text-muted-foreground">
                              <span className="font-mono">{user.username}</span>
                              {user.email ? ` · ${user.email}` : ''}
                            </span>
                          </span>
                        </span>
                      </td>
                      <td className="px-3 py-3">
                        <span
                          className={cn(
                            'rounded px-2 py-0.5 font-mono text-xs',
                            user.role === 'administrator' ? 'bg-foreground text-background' : 'bg-secondary text-ink-2 dark:text-muted-foreground',
                          )}
                        >
                          {user.role}
                        </span>
                      </td>
                      <td className="px-3 py-3">
                        <span
                          className={cn(
                            'inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-semibold',
                            user.is_active ? 'bg-success-bg text-success' : 'bg-neutral-bg text-neutral',
                          )}
                        >
                          <span aria-hidden="true" className={cn('h-1.5 w-1.5 rounded-full', user.is_active ? 'bg-success' : 'bg-neutral-dot')} />
                          {user.is_active ? '활성' : '비활성'}
                        </span>
                      </td>
                      <td className="px-3 py-3">
                        <OTPStatusBadge otpEnabled={user.otp_enabled} otpVerified={user.otp_verified} />
                      </td>
                      <td className="px-3 py-3 text-muted-foreground">
                        {user.last_login_at ? formatRelativeTime(user.last_login_at) : '—'}
                      </td>
                      <td className="px-5 py-3">
                        <div className="flex items-center justify-end gap-1">
                          <Button size="sm" variant="ghost" onClick={() => setOtpManageUser(user)} aria-label={`${display} OTP 관리`}>
                            OTP 관리
                          </Button>
                          <Button size="sm" variant="ghost" onClick={() => setEditUser(user)} aria-label={`${display} 수정`}>
                            수정
                          </Button>
                          <Button
                            size="sm"
                            variant="ghost"
                            className="text-danger hover:bg-danger-bg hover:text-danger"
                            onClick={() => setDeleteUser(user)}
                            aria-label={`${display} 삭제`}
                          >
                            삭제
                          </Button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
                {shown.length === 0 && (
                  <tr className="border-t border-line-soft dark:border-border">
                    <td colSpan={6} className="px-5 py-8 text-center text-sm text-muted-foreground">검색 결과가 없습니다.</td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <InviteUserDialog open={inviteOpen} onClose={() => setInviteOpen(false)} onInvited={refetch} />
      <EditUserDialog open={!!editUser} onClose={() => setEditUser(null)} user={editUser} onUpdated={refetch} />
      <DeleteUserDialog open={!!deleteUser} onClose={() => setDeleteUser(null)} user={deleteUser} onDeleted={refetch} />
      <OTPManageDialog
        open={!!otpManageUser}
        onClose={() => setOtpManageUser(null)}
        user={otpManageUser}
        onUpdated={refetch}
      />
    </div>
  )
}
