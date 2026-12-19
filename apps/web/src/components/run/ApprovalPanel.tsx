import { useCallback, useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/osi/ConfirmDialog'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useAuth } from '@/hooks/useAuth'
import { formatRelativeTime } from '@/lib/format'
import { runApi } from '@/services/run-api'
import type { Run, RunApproval, Workspace } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface ApprovalPanelProps {
  run: Run
  /** 승인 필수 여부·필요한 승인 수를 본다 */
  workspace?: Workspace
  onApproved: () => void
}

/** 삭제 목록은 이만큼만 펼친다 (나머지는 리소스 변경 목록에서 본다) */
const SHOWN_DELETIONS = 8

/**
 * 승인 결정 띠: Run 이 승인을 기다리는 동안 단계 카드 바로 아래 전체 폭으로 둔다.
 * 지우는 리소스가 있으면 그 주소를 보여 주고, 확인 표시를 해야 승인할 수 있다.
 * 승인 필수 워크스페이스는 서로 다른 사람의 표를 모은다.
 */
export function ApprovalPanel({ run, workspace, onApproved }: ApprovalPanelProps) {
  const { hasPermission } = useOsiAuth()
  const { user } = useAuth()
  const [approving, setApproving] = useState(false)
  const [rejecting, setRejecting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [info, setInfo] = useState<string | null>(null)
  const [votes, setVotes] = useState<RunApproval[]>([])
  const [deletionsChecked, setDeletionsChecked] = useState(false)
  const [confirmDiscard, setConfirmDiscard] = useState(false)

  const multi = !!workspace?.approval_required
  const required = Math.max(1, workspace?.required_approvals ?? 1)
  const waiting = run.status === 'needs_confirmation'

  const loadVotes = useCallback(async () => {
    if (!multi) return
    try {
      const res = await runApi.approvals(run.id)
      setVotes((res.data.approvals ?? []).filter(v => v.status === 'approved'))
    } catch {
      // 표 목록을 못 읽어도 승인 버튼은 쓸 수 있다 (서버가 표를 센다)
    }
  }, [multi, run.id])

  useEffect(() => {
    if (waiting) void loadVotes()
  }, [waiting, loadVotes])

  if (!waiting) {
    return (
      <section className="rounded-card border bg-card px-5 py-6 text-center text-sm text-muted-foreground">
        승인 대기 상태가 아닙니다.
      </section>
    )
  }

  const canApprove = hasPermission('run:approve')
  const verb = run.operation === 'destroy' ? 'Destroy' : 'Apply'
  const alreadyVoted = multi && !!user && votes.some(v => v.approver_id === user.username)
  const lastVote = !multi || votes.length + 1 >= required

  const summary = run.plan_summary
  const total = summary ? summary.additions + summary.changes + summary.destructions : 0
  // 교체(replace)도 한 번 지우고 다시 만든다
  const deletions = (summary?.resources ?? []).filter(r => r.action === 'delete' || r.action === 'replace')
  const deletionCount = Math.max(summary?.destructions ?? 0, deletions.length)
  const needsDeletionCheck = deletionCount > 0

  const handleApprove = async () => {
    setApproving(true)
    setError(null)
    setInfo(null)
    try {
      const res = await runApi.approve(run.id)
      if (res.data?.approved === false) {
        const got = res.data.approvals ?? votes.length + 1
        const need = res.data.required_approvals ?? required
        setInfo(`승인을 기록했습니다 (${got}/${need}). ${need - got}명이 더 승인해야 ${verb} 합니다.`)
        await loadVotes()
        return
      }
      onApproved()
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '승인에 실패했습니다.'))
    } finally {
      setApproving(false)
    }
  }

  const handleReject = async () => {
    setRejecting(true)
    setError(null)
    try {
      await runApi.discard(run.id)
      onApproved()
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '폐기에 실패했습니다.'))
    } finally {
      // 실패해도 닫아서 패널의 오류가 보이게 한다
      setConfirmDiscard(false)
      setRejecting(false)
    }
  }

  return (
    <section
      aria-labelledby="run-approval"
      className="grid gap-5 rounded-card border-[1.5px] border-signal-edge bg-signal-bg p-5 dark:border-signal-edge-dark dark:bg-signal-bg-dark md:grid-cols-[minmax(0,1fr)_240px]"
    >
      <div className="flex min-w-0 flex-col gap-3">
        <div className="flex flex-col gap-1">
          <h2 id="run-approval" className="text-base font-semibold">
            {verb} 승인이 필요합니다
          </h2>
          <p className="text-[13.5px] text-ink-2 dark:text-foreground">
            {summary && total > 0 ? (
              <>
                이 Plan 은{' '}
                <span className="font-mono text-success">+{summary.additions}</span> 추가,{' '}
                <span className="font-mono text-warning">~{summary.changes}</span> 변경,{' '}
                <span className="font-mono text-danger">−{summary.destructions}</span> 삭제를 합니다.
              </>
            ) : (
              '승인하면 이 Plan 그대로 적용합니다.'
            )}
          </p>
        </div>

        {needsDeletionCheck && deletions.length > 0 && (
          <div className="flex flex-col gap-1.5">
            <h3 className="text-[13px] font-semibold text-danger">지우는 리소스 {deletionCount}개</h3>
            <ul className="flex flex-col gap-0.5 font-mono text-[12.5px] text-ink-2 dark:text-foreground">
              {deletions.slice(0, SHOWN_DELETIONS).map(r => (
                <li key={r.address} className="break-all">
                  <span className="text-danger">{r.action === 'replace' ? '± ' : '− '}</span>
                  {r.address}
                </li>
              ))}
            </ul>
            {deletions.length > SHOWN_DELETIONS && (
              <p className="text-[12.5px] text-muted-foreground">
                외 {deletions.length - SHOWN_DELETIONS}개는 아래 리소스 변경 목록에 있습니다.
              </p>
            )}
          </div>
        )}

        {multi && (
          <div aria-label="승인 현황" className="flex flex-col gap-1.5 rounded-lg border bg-card px-3 py-2.5 text-[12.5px]">
            <p className="font-medium">
              승인 <span className="font-mono">{votes.length}/{required}</span>
              <span className="ml-1 text-muted-foreground">— 서로 다른 {required}명이 승인해야 {verb} 합니다</span>
            </p>
            {votes.length > 0 && (
              <ul className="flex flex-col gap-0.5 text-muted-foreground">
                {votes.map(v => (
                  <li key={v.id}>
                    <span className="font-mono text-foreground">{v.approver_id}</span>
                    {v.responded_at && <> · {formatRelativeTime(v.responded_at)}</>}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}

        <p className="text-[12.5px] leading-relaxed text-ink-2 dark:text-muted-foreground">
          승인하면 이 Plan 을 만든 Pod 가 그대로 {verb} 합니다. 그 사이 코드나 State 는 바뀌지 않습니다. 보존된 Pod 는
          정해진 시간(기본 1시간)이 지나면 정리되고, 그 뒤에는 Plan 을 다시 실행해야 합니다.
        </p>
      </div>

      <div className="flex flex-col gap-2 md:justify-center">
        {info && <p role="status" className="text-sm text-ink-2 dark:text-foreground">{info}</p>}
        {error && <p role="alert" className="text-sm text-danger">{error}</p>}
        {canApprove ? (
          <>
            {needsDeletionCheck && (
              <label className="flex items-start gap-2 text-[13px] font-medium">
                <input
                  type="checkbox"
                  checked={deletionsChecked}
                  onChange={e => setDeletionsChecked(e.target.checked)}
                  className="mt-0.5 h-4 w-4 shrink-0 accent-[#12161C]"
                />
                삭제 {deletionCount}개를 확인했습니다
              </label>
            )}
            <Button
              size="lg"
              className="font-semibold"
              onClick={handleApprove}
              disabled={approving || rejecting || alreadyVoted || (needsDeletionCheck && !deletionsChecked)}
            >
              {approving
                ? '승인 중...'
                : alreadyVoted
                  ? '이미 승인했습니다'
                  : lastVote
                    ? `승인하고 ${verb}`
                    : `승인 (${votes.length + 1}/${required})`}
            </Button>
            <Button size="lg" variant="dangerOutline" onClick={() => setConfirmDiscard(true)} disabled={approving || rejecting}>
              {rejecting ? '폐기 중...' : 'Plan 폐기'}
            </Button>
          </>
        ) : (
          <p className="text-[13px] text-muted-foreground">승인 권한이 없습니다.</p>
        )}
      </div>
      <ConfirmDialog
        open={confirmDiscard}
        onOpenChange={setConfirmDiscard}
        title="이 Plan 을 버립니다"
        destructive
        busy={rejecting}
        confirmLabel="Plan 폐기"
        onConfirm={handleReject}
        description={`보존된 Plan Pod 를 정리하고 이 Run 을 끝냅니다. 적용하려면 Plan 을 다시 실행해야 합니다.`}
      />
    </section>
  )
}
