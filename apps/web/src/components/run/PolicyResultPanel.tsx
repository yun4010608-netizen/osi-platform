import { useMemo } from 'react'
import { Check, ShieldAlert, ShieldX, AlertTriangle } from 'lucide-react'
import { cn } from '@/lib/utils'
import { parsePolicyResult } from '@/lib/run-display'
import type { Run } from '@/types'

/**
 * 정책 검사 결과 (plan-policy-enforcement).
 * run.policy_result(JSON 문자열)를 파싱해 위반 · 경고를 위에, 통과 수를 아래에 둔다.
 */
export function PolicyResultPanel({ run }: { run: Run }) {
  const result = useMemo(() => parsePolicyResult(run.policy_result), [run.policy_result])
  const status = run.policy_status ?? 'none'
  const violations = result?.violations ?? []
  const passed = result ? Math.max(result.evaluated - violations.length, 0) : null

  const badge =
    status === 'blocked'
      ? { label: '차단', className: 'bg-policy-bg text-policy' }
      : status === 'warned'
        ? { label: `경고 ${violations.length}`, className: 'bg-warning-bg text-warning' }
        : status === 'error'
          ? { label: '평가 오류', className: 'bg-warning-bg text-warning' }
          : { label: '통과', className: 'bg-success-bg text-success' }

  return (
    <section aria-labelledby="run-policy" className="overflow-hidden rounded-card border bg-card">
      <div className="flex items-center justify-between gap-2 px-5 py-4">
        <h2 id="run-policy" className="text-[15px] font-semibold">정책 검사</h2>
        <span className={cn('inline-flex rounded-full px-2.5 py-0.5 text-xs font-semibold', badge.className)}>{badge.label}</span>
      </div>

      {status === 'blocked' && (
        <p className="flex items-center gap-2 border-t border-line-soft bg-policy-bg/50 px-5 py-3 text-[13px] font-medium text-policy dark:border-border">
          <ShieldX className="h-4 w-4 flex-none" aria-hidden="true" />
          필수 정책 위반으로 이 Plan 의 Apply 가 차단되었습니다.
        </p>
      )}
      {status === 'warned' && (
        <p className="flex items-center gap-2 border-t border-line-soft px-5 py-3 text-[13px] text-warning dark:border-border">
          <ShieldAlert className="h-4 w-4 flex-none" aria-hidden="true" />
          권고 정책 경고가 있습니다. Apply 는 계속 진행할 수 있습니다.
        </p>
      )}
      {status === 'error' && violations.length === 0 && (
        <p className="flex items-center gap-2 border-t border-line-soft px-5 py-3 text-[13px] text-warning dark:border-border">
          <AlertTriangle className="h-4 w-4 flex-none" aria-hidden="true" />
          정책 평가 중 오류가 발생했습니다. Apply 진행에는 영향을 주지 않았습니다.
        </p>
      )}

      <ul className="text-[13px]">
        {violations.map((v, i) => {
          const mandatory = v.enforcement_level === 'mandatory'
          return (
            <li
              key={`${v.policy_id}-${i}`}
              className={cn(
                'flex flex-col gap-1.5 border-t border-line-soft px-5 py-3 dark:border-border',
                mandatory ? 'bg-policy-bg/40' : 'bg-warning-bg/40',
              )}
            >
              <span className="flex items-center gap-2">
                {mandatory ? (
                  <ShieldX className="h-[15px] w-[15px] flex-none text-policy" aria-hidden="true" />
                ) : (
                  <AlertTriangle className="h-[15px] w-[15px] flex-none text-warning" aria-hidden="true" />
                )}
                <span className="flex-1 font-mono">{v.policy_name || v.policy_id}</span>
                <span
                  className={cn(
                    'rounded border px-1.5 text-xs',
                    mandatory ? 'border-policy/40 text-policy' : 'border-warning/40 text-warning',
                  )}
                >
                  {mandatory ? '필수' : '권고'}
                </span>
              </span>
              {v.error ? (
                <span className="pl-[23px] text-muted-foreground">평가 오류: {v.error}</span>
              ) : (
                <ul className="list-disc space-y-0.5 pl-[39px] text-ink-2 dark:text-muted-foreground">
                  {v.messages.map((m, j) => (
                    <li key={j}>{m}</li>
                  ))}
                </ul>
              )}
            </li>
          )
        })}
        {passed !== null && passed > 0 && (
          <li className="flex items-center gap-2 border-t border-line-soft px-5 py-3 dark:border-border">
            <Check className="h-[15px] w-[15px] flex-none text-success" strokeWidth={2.4} aria-hidden="true" />
            <span className="flex-1">
              {violations.length === 0 ? `모든 정책을 통과했습니다 (${result!.evaluated}개 평가).` : `나머지 ${passed}개 정책 통과`}
            </span>
          </li>
        )}
        {passed === null && status === 'passed' && (
          <li className="flex items-center gap-2 border-t border-line-soft px-5 py-3 dark:border-border">
            <Check className="h-[15px] w-[15px] flex-none text-success" strokeWidth={2.4} aria-hidden="true" />
            모든 정책을 통과했습니다.
          </li>
        )}
      </ul>
    </section>
  )
}
