import { useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle,
} from '@/components/ui/dialog'
import { ApiTokensTab } from '@/components/settings/ApiTokensTab'
import { useAuth } from '@/hooks/useAuth'
import { useOrganization } from '@/hooks/useOrganization'
import { useToast } from '@/hooks/use-toast'
import { authApi } from '@/services/auth-api'
import { getApiErrorMessage } from '@/utils/api-error'

function initials(name: string): string {
  const parts = name.split(/[\s._-]+/).filter(Boolean)
  return (parts.length > 1 ? parts[0][0] + parts[1][0] : name.slice(0, 2)).toUpperCase()
}

/** 내 계정: 프로필 · 보안(비밀번호 · 2단계 인증) · CLI 로 연결 · API 토큰 */
export default function AccountSettingsPage() {
  const { user } = useAuth()
  const { org } = useOrganization()
  const [passwordOpen, setPasswordOpen] = useState(false)
  const host = typeof window !== 'undefined' ? window.location.host : ''

  if (!user) return null
  const display = user.name || user.username
  const adminTeams = (user.teams ?? []).filter((t) => t.team_role === 'admin').map((t) => t.name)

  return (
    <div className="flex flex-col gap-5">
      <section aria-label="프로필" className="flex flex-wrap items-center gap-4 rounded-card border bg-card p-5">
        <span
          aria-hidden="true"
          className="flex h-14 w-14 flex-none items-center justify-center rounded-full bg-foreground text-lg font-semibold text-background"
        >
          {initials(display)}
        </span>
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <h1 className="text-[26px] font-semibold leading-tight tracking-[-0.02em]">{display}</h1>
          <p className="flex flex-wrap items-center gap-x-1.5 text-[13px] text-muted-foreground">
            <span className="font-mono">{user.username}</span>
            {user.email && <span>· {user.email}</span>}
            <span>·</span>
            <span className="rounded bg-secondary px-1.5 font-mono text-xs text-ink-2 dark:text-muted-foreground">{user.role}</span>
            {adminTeams.length > 0 && <span>· {adminTeams.join(', ')} 팀 관리자</span>}
          </p>
        </div>
      </section>

      <div className="flex flex-wrap items-start gap-5">
        <section aria-labelledby="acct-sec" className="flex min-w-0 flex-[1_1_380px] flex-col gap-4 rounded-card border bg-card p-5">
          <h2 id="acct-sec" className="text-base font-semibold">보안</h2>
          <div className="flex flex-col divide-y rounded-inner border">
            <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
              <div className="flex flex-col">
                <span className="text-sm font-medium">비밀번호</span>
                <span className="text-xs text-muted-foreground">로컬 계정 비밀번호를 바꿉니다</span>
              </div>
              <Button variant="outline" size="sm" onClick={() => setPasswordOpen(true)}>변경</Button>
            </div>
            <div className="flex flex-col px-4 py-3">
              <span className="text-sm font-medium">2단계 인증</span>
              <span className="text-xs text-muted-foreground">
                로그인할 때 인증 앱 코드를 확인합니다. 등록을 초기화하려면 관리자에게 요청하세요 (사용자 · 팀 &gt; OTP 관리).
              </span>
            </div>
          </div>
        </section>

        <section aria-labelledby="acct-cli" className="flex min-w-0 flex-[1_1_380px] flex-col gap-3 rounded-card border bg-card p-5">
          <h2 id="acct-cli" className="text-base font-semibold">CLI로 연결</h2>
          <ol className="flex list-decimal flex-col gap-1.5 pl-5 text-[13px]">
            <li>
              <code className="rounded bg-background px-1.5 py-px font-mono text-xs">tofu login {host}</code> 실행
            </li>
            <li>열린 브라우저에서 토큰 발급을 승인</li>
            <li>
              코드에 아래 블록을 두고 <code className="rounded bg-background px-1.5 py-px font-mono text-xs">tofu init</code>
            </li>
          </ol>
          <pre className="overflow-x-auto rounded-inner bg-[#0B0E12] p-4 font-mono text-[12.5px] leading-relaxed text-[#C9CED6]">
{`terraform {
  cloud {
    hostname     = "${host}"
    organization = "${org?.name ?? '<조직>'}"
    workspaces { name = "<워크스페이스>" }
  }
}`}
          </pre>
        </section>
      </div>

      <ApiTokensTab />

      <ChangePasswordForm open={passwordOpen} onOpenChange={setPasswordOpen} />
    </div>
  )
}

/** 비밀번호 바꾸기 (지금 비밀번호 · 새 비밀번호 · 확인) */
function ChangePasswordForm({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { toast } = useToast()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const mismatch = confirm.length > 0 && next !== confirm

  function close() {
    setCurrent('')
    setNext('')
    setConfirm('')
    setError(null)
    onOpenChange(false)
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!current || !next || next !== confirm) return
    setSaving(true)
    setError(null)
    try {
      await authApi.changePassword(current, next)
      toast({ title: '비밀번호를 바꿨습니다.' })
      close()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '비밀번호를 바꾸지 못했습니다.'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(v) => (v ? onOpenChange(true) : close())}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>비밀번호 변경</DialogTitle>
          <DialogDescription>바꾼 뒤에는 새 비밀번호로 로그인합니다.</DialogDescription>
        </DialogHeader>
        <form onSubmit={handleSubmit} className="flex flex-col gap-3.5">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="pw-current">지금 비밀번호</Label>
            <Input id="pw-current" type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} required />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="pw-next">새 비밀번호</Label>
            <Input id="pw-next" type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} required />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="pw-confirm">새 비밀번호 확인</Label>
            <Input id="pw-confirm" type="password" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} required />
            {mismatch && <p className="text-xs text-danger">새 비밀번호가 서로 다릅니다.</p>}
          </div>
          {error && <p role="alert" className="text-sm text-danger">{error}</p>}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={close} disabled={saving}>취소</Button>
            <Button type="submit" disabled={saving || !current || !next || next !== confirm}>
              {saving ? '바꾸는 중...' : '변경'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
