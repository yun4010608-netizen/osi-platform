import { useState, type FormEvent } from 'react'
import { AlertTriangle, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle,
} from '@/components/ui/dialog'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useToast } from '@/hooks/use-toast'
import { formatRelativeTime } from '@/lib/format'
import { orgApi } from '@/services/org-api'
import type { Organization } from '@/types'
import { getApiErrorDetail, getApiErrorMessage, getApiErrorStatus } from '@/utils/api-error'

interface OrgSettingsTabProps {
  org: Organization
  /** 이름을 바꾼 뒤 조직 정보를 다시 읽는다 */
  onChanged?: () => void
}

/** 서버 규칙과 같다: 1~255자, '/' 와 제어 문자 금지 */
function nameProblem(name: string): string | null {
  const trimmed = name.trim()
  if (trimmed.length === 0 || trimmed.length > 255) return '조직 이름은 1~255자여야 합니다.'
  if (trimmed.includes('/') || [...trimmed].some((c) => c.charCodeAt(0) < 32)) {
    return "조직 이름에 '/' 나 제어 문자를 쓸 수 없습니다."
  }
  return null
}

/** 조직 일반: 정보 · 이름 바꾸기(관리자) · 진행 중인 이름 변경 */
export function OrgSettingsTab({ org, onChanged }: OrgSettingsTabProps) {
  const { userRole } = useOsiAuth()
  const { toast } = useToast()
  // 서버는 이름 변경을 관리자에게만 허용한다 (require_admin)
  const isAdmin = userRole === 'administrator'
  const pending = org.pending_name ?? null

  const [name, setName] = useState(org.name)
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [blocked, setBlocked] = useState<string[]>([])

  const trimmed = name.trim()
  const problem = trimmed === org.name ? null : nameProblem(name)
  const changed = trimmed !== org.name

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!changed || problem || pending) return
    setError(null)
    setBlocked([])
    setConfirmOpen(true)
  }

  const handleRename = async () => {
    setSaving(true)
    setError(null)
    setBlocked([])
    try {
      const { data } = await orgApi.update({ name: trimmed })
      toast({ title: `조직 이름을 '${data.name}' 으로 바꿨습니다.` })
      setConfirmOpen(false)
      onChanged?.()
    } catch (err: unknown) {
      const status = getApiErrorStatus(err)
      setError(getApiErrorMessage(err, '조직 이름을 바꾸지 못했습니다.'))
      if (status === 409) {
        const workspaces = getApiErrorDetail<{ workspaces: string[] }>(err)?.workspaces
        setBlocked(Array.isArray(workspaces) ? workspaces : [])
      }
      setConfirmOpen(false)
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="flex flex-col gap-5">
      {pending && (
        <div role="status" className="flex items-start gap-3 rounded-card border border-[#E7C59A] bg-warning-bg px-5 py-4">
          <Loader2 className="mt-0.5 h-4 w-4 flex-none animate-spin text-warning" aria-hidden="true" />
          <div className="flex flex-col gap-0.5 text-[13px]">
            <span className="font-semibold text-warning">
              이름을 바꾸는 중입니다: <span className="font-mono">{org.name}</span> → <span className="font-mono">{pending}</span>
            </span>
            <span className="text-ink-2 dark:text-muted-foreground">
              상태 파일 키를 새 경로로 옮기고 있습니다. 중간에 서버가 멈췄다면 다시 켜질 때 이어서 끝냅니다. 끝날 때까지 이름을 다시 바꿀 수 없습니다.
            </span>
          </div>
        </div>
      )}

      <section aria-labelledby="org-info-h" className="rounded-card border bg-card p-5">
        <h2 id="org-info-h" className="mb-4 text-base font-semibold">조직 정보</h2>
        <dl className="grid grid-cols-[repeat(auto-fit,minmax(min(160px,100%),1fr))] gap-4 text-[13px]">
          <div className="flex flex-col gap-1">
            <dt className="text-muted-foreground">이름</dt>
            <dd className="font-semibold">{org.name}</dd>
          </div>
          <div className="flex flex-col gap-1">
            <dt className="text-muted-foreground">슬러그</dt>
            <dd className="font-mono">{org.slug}</dd>
          </div>
          <div className="flex flex-col gap-1">
            <dt className="text-muted-foreground">멤버</dt>
            <dd className="tabular font-semibold">{org.member_count}</dd>
          </div>
          <div className="flex flex-col gap-1">
            <dt className="text-muted-foreground">프로젝트</dt>
            <dd className="tabular font-semibold">{org.project_count}</dd>
          </div>
          <div className="flex flex-col gap-1">
            <dt className="text-muted-foreground">만든 날</dt>
            <dd>{formatRelativeTime(org.created_at)}</dd>
          </div>
        </dl>
      </section>

      <section aria-labelledby="org-rename-h" className="rounded-card border bg-card p-5">
        <h2 id="org-rename-h" className="mb-1 text-base font-semibold">이름 바꾸기</h2>
        <p className="mb-4 text-[13px] text-muted-foreground">
          이름을 바꾸면 모든 워크스페이스의 State 파일 키(<span className="font-mono">organizations/&lt;이름&gt;/…</span>)를 새 경로로 옮깁니다.
          실행 중이거나 승인을 기다리는 Run 이 있으면 바꿀 수 없습니다.
        </p>
        {isAdmin ? (
          <form onSubmit={handleSubmit} className="flex flex-col gap-3">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="org-name">새 이름</Label>
              <Input
                id="org-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                disabled={saving || !!pending}
                aria-invalid={!!problem}
                aria-describedby={problem ? 'org-name-problem' : undefined}
                className="max-w-md"
              />
              {problem && <p id="org-name-problem" className="text-xs text-danger">{problem}</p>}
            </div>
            {error && (
              <div role="alert" className="flex flex-col gap-1.5 rounded-inner border border-danger-line bg-danger-bg px-4 py-3 text-[13px] text-danger">
                <span className="flex items-center gap-2 font-medium">
                  <AlertTriangle className="h-4 w-4 flex-none" aria-hidden="true" />
                  {error}
                </span>
                {blocked.length > 0 && (
                  <ul aria-label="Run 이 끝나길 기다리는 워크스페이스" className="flex flex-wrap gap-1.5 pl-6">
                    {blocked.map((ws) => (
                      <li key={ws} className="rounded bg-card px-1.5 font-mono text-xs text-foreground">{ws}</li>
                    ))}
                  </ul>
                )}
              </div>
            )}
            <div>
              <Button type="submit" disabled={saving || !changed || !!problem || !!pending}>
                이름 바꾸기
              </Button>
            </div>
          </form>
        ) : (
          <p className="text-[13px] text-muted-foreground">조직 이름은 관리자만 바꿀 수 있습니다.</p>
        )}
      </section>

      <Dialog open={confirmOpen} onOpenChange={(v) => !saving && setConfirmOpen(v)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>조직 이름 바꾸기</DialogTitle>
            <DialogDescription>
              <span className="font-mono">{org.name}</span> → <span className="font-mono">{trimmed}</span>. 상태 파일 키를 옮기는
              동안 이 조직의 워크스페이스를 잠급니다. 옮기다 실패하면 되돌립니다.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setConfirmOpen(false)} disabled={saving}>취소</Button>
            <Button onClick={handleRename} disabled={saving}>
              {saving && <Loader2 className="h-4 w-4 animate-spin" />}
              {saving ? '바꾸는 중...' : '바꾸기'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
