import { useState } from 'react'
import { Plus, AlertCircle, Trash2, Pencil } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { useApiTokens } from '@/hooks/useApiTokens'
import { useToast } from '@/hooks/use-toast'
import { isExpiringBadge } from '@/utils/token-expiry'
import { CreateTokenDialog } from './CreateTokenDialog'
import { EditTokenDialog } from './EditTokenDialog'
import { TokenCreatedDialog } from './TokenCreatedDialog'
import { RevokeTokenDialog } from './RevokeTokenDialog'
import type { TokenListItem, TokenCreateResponse, TokenUpdateRequest } from '@/types'
import { serverTime } from '@/lib/run-display'

function formatDate(dateStr: string | null): string {
  if (!dateStr) return '-'
  return new Date(serverTime(dateStr)).toLocaleString('ko-KR', {
    year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit',
  })
}

/** UTC 문자열을 Date로 파싱 (시간대 표시 없는 경우 보정) */
function parseUtcDate(dateStr: string): Date {
  return new Date(serverTime(dateStr))
}

function tokenStatus(token: TokenListItem): { label: string; active: boolean } {
  if (!token.is_active) return { label: '비활성', active: false }
  if (parseUtcDate(token.expires_at) < new Date()) return { label: '만료됨', active: false }
  return { label: '활성', active: true }
}

function scopeLabel(scopeType: string): string {
  switch (scopeType) {
    case 'organization': return 'Organization'
    case 'project': return 'Project'
    case 'workspace': return 'Workspace'
    default: return scopeType
  }
}

/** API Tokens 관리 탭 */
export function ApiTokensTab() {
  const { tokens, loading, error, createToken, revokeToken, revokeExpired, updateToken } = useApiTokens()
  const { toast } = useToast()

  const [createOpen, setCreateOpen] = useState(false)
  const [createdToken, setCreatedToken] = useState<TokenCreateResponse | null>(null)
  const [editTarget, setEditTarget] = useState<TokenListItem | null>(null)
  const [revokeTarget, setRevokeTarget] = useState<TokenListItem | null>(null)
  const [revokingExpired, setRevokingExpired] = useState(false)

  // 만료된 토큰이 있는지 계산
  const hasExpiredTokens = tokens.some(
    (t) => !t.is_active || parseUtcDate(t.expires_at) < new Date()
  )

  async function handleCreate(req: Parameters<typeof createToken>[0]) {
    const result = await createToken(req)
    setCreateOpen(false)
    setCreatedToken(result)
  }

  async function handleUpdate(tokenId: string, req: TokenUpdateRequest) {
    await updateToken(tokenId, req)
    setEditTarget(null)
    toast({ title: '토큰 권한이 수정되었습니다.' })
  }

  async function handleRevoke(tokenId: string) {
    try {
      await revokeToken(tokenId)
      setRevokeTarget(null)
      toast({ title: '토큰이 폐기되었습니다.' })
    } catch {
      toast({ title: '토큰 폐기에 실패했습니다.', variant: 'destructive' })
    }
  }

  async function handleRevokeExpired() {
    setRevokingExpired(true)
    try {
      const count = await revokeExpired()
      toast({ title: `만료된 토큰 ${count}건을 폐기했습니다.` })
    } catch {
      toast({ title: '만료된 토큰 폐기에 실패했습니다.', variant: 'destructive' })
    } finally {
      setRevokingExpired(false)
    }
  }

  if (loading) {
    return (
      <div className="space-y-3 pt-4">
        {Array.from({ length: 3 }).map((_, i) => (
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
    <section aria-labelledby="tokens-h" className="overflow-hidden rounded-card border bg-card">
      <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
        <div className="flex flex-col gap-0.5">
          <h2 id="tokens-h" className="text-base font-semibold">
            API 토큰 <span className="font-medium text-muted-foreground">{tokens.length}</span>
          </h2>
          <span className="text-xs text-muted-foreground">
            API 호출과 CLI 인증에 씁니다. 토큰 값은 만들 때 한 번만 보여 줍니다. 범위를 좁게 주세요.
          </span>
        </div>
        <div className="flex items-center gap-2">
          {hasExpiredTokens && (
            <Button
              size="sm"
              variant="dangerOutline"
              disabled={revokingExpired}
              onClick={handleRevokeExpired}
            >
              <Trash2 className="h-4 w-4" />
              {revokingExpired ? '처리 중...' : '만료 토큰 일괄 폐기'}
            </Button>
          )}
          <Button size="sm" onClick={() => setCreateOpen(true)}>
            <Plus className="h-4 w-4" strokeWidth={2} />
            토큰 생성
          </Button>
        </div>
      </div>

      {tokens.length === 0 ? (
        <p className="border-t border-line-soft px-5 py-10 text-center text-sm text-muted-foreground dark:border-border">
          생성된 API 토큰이 없습니다.
        </p>
      ) : (
        <div className="relative overflow-x-auto">
          <table className="w-full min-w-[820px] border-collapse text-[13px]">
            <thead>
              <tr className="bg-muted text-left text-xs text-muted-foreground">
                <th scope="col" className="px-5 py-2.5 font-medium">설명</th>
                <th scope="col" className="px-3 py-2.5 font-medium">범위</th>
                <th scope="col" className="px-3 py-2.5 font-medium">생성일</th>
                <th scope="col" className="px-3 py-2.5 font-medium">만료일</th>
                <th scope="col" className="px-3 py-2.5 font-medium">마지막 사용</th>
                <th scope="col" className="px-3 py-2.5 font-medium">상태</th>
                <th scope="col" className="px-5 py-2.5 font-medium"><span className="sr-only">작업</span></th>
              </tr>
            </thead>
            <tbody>
              {tokens.map(token => (
                <tr key={token.id} className="border-t border-line-soft dark:border-border">
                  <td className="px-3 py-3">{token.description}</td>
                  <td className="px-3 py-3">
                    <span className="flex items-center gap-1.5">
                      <Badge variant="secondary">{scopeLabel(token.scope_type)}</Badge>
                      {token.scope_resources.length > 0 && (
                        <span
                          className="text-xs text-muted-foreground"
                          title={token.scope_resources.join(', ')}
                        >
                          {token.scope_resources.length}개
                        </span>
                      )}
                    </span>
                  </td>
                  <td className="px-3 py-3">{formatDate(token.created_at)}</td>
                  <td className="px-3 py-3">
                    <span className="flex items-center gap-1.5">
                      {formatDate(token.expires_at)}
                      {isExpiringBadge(parseUtcDate(token.expires_at)) && (
                        <Badge variant="destructive" className="text-xs px-1.5 py-0">
                          만료 임박
                        </Badge>
                      )}
                    </span>
                  </td>
                  <td className="px-3 py-3">{formatDate(token.last_used_at)}</td>
                  <td className="px-3 py-3">
                    {(() => {
                      const s = tokenStatus(token)
                      return (
                        <Badge
                          variant={s.active ? 'default' : 'secondary'}
                          className={s.active ? 'bg-success-bg text-success' : ''}
                        >
                          {s.label}
                        </Badge>
                      )
                    })()}
                  </td>
                  <td className="px-3 py-3">
                    <div className="flex items-center gap-1">
                      {tokenStatus(token).active && (
                        <Button
                          size="sm"
                          variant="ghost"
                          onClick={() => setEditTarget(token)}
                        >
                          <Pencil className="mr-1 h-3.5 w-3.5" />
                          권한 수정
                        </Button>
                      )}
                      <Button
                        size="sm"
                        variant="ghost"
                        className="text-danger hover:bg-danger-bg hover:text-danger"
                        onClick={() => setRevokeTarget(token)}
                      >
                        <Trash2 className="mr-1 h-3.5 w-3.5" />
                        {tokenStatus(token).active ? '폐기' : '삭제'}
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <CreateTokenDialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        onCreated={handleCreate}
      />
      <EditTokenDialog
        open={!!editTarget}
        token={editTarget}
        onClose={() => setEditTarget(null)}
        onSave={handleUpdate}
      />
      <TokenCreatedDialog
        open={!!createdToken}
        token={createdToken}
        onClose={() => setCreatedToken(null)}
      />
      <RevokeTokenDialog
        open={!!revokeTarget}
        token={revokeTarget}
        onClose={() => setRevokeTarget(null)}
        onConfirm={handleRevoke}
      />
    </section>
  )
}
