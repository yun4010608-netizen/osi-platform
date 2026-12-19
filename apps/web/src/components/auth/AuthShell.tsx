import type { ReactNode } from 'react'
import { OsiMark } from '@/components/osi/OsiMark'
import { RAIL_STAGES } from '@/lib/run-status'
import { cn } from '@/lib/utils'

/** 로그인 · OAuth 콜백 화면의 틀: 왼쪽 소개 (어두운 면), 오른쪽 폼 */
export function AuthShell({ children }: { children: ReactNode }) {
  const host = typeof window !== 'undefined' ? window.location.host : ''
  return (
    <div className="flex min-h-screen flex-col bg-card lg:flex-row">
      <section
        aria-label="OSI Platform 소개"
        className="flex flex-col justify-between gap-12 bg-console px-6 py-6 text-[#C9CED6] lg:flex-[1_1_520px] lg:px-14 lg:py-12"
      >
        <div className="flex items-center gap-3">
          <OsiMark size={36} />
          <span className="flex flex-col leading-tight">
            <span className="text-xl font-bold lowercase tracking-[-0.02em] text-white">OSI Platform</span>
            <span className="font-mono text-xs text-rail-dim">owen self infra</span>
          </span>
        </div>
        <div className="hidden max-w-[520px] flex-col gap-7 lg:flex">
          <p className="text-balance text-[40px] font-semibold leading-[1.2] tracking-[-0.03em] text-white">
            인프라 변경을 한 곳에서 검토하고, 안전하게 적용하세요.
          </p>
          <ol aria-hidden="true" className="grid grid-cols-5 gap-1.5">
            {RAIL_STAGES.map((stage, i) => (
              <li key={stage} className="flex flex-col gap-2">
                <span className={cn('h-1.5 rounded-[3px]', i < 3 ? 'bg-rail-bright' : i === 3 ? 'bg-signal' : 'bg-rail-chip')} />
                <span className={cn('text-xs', i === 3 ? 'font-semibold text-signal' : i < 3 ? 'text-rail-text' : 'text-rail-label')}>
                  {stage}
                </span>
              </li>
            ))}
          </ol>
          <p className="text-pretty text-[15px] leading-[1.7] text-rail-text">
            OpenTofu · Terraform 코드를 그대로 씁니다. Plan 은 정책 검사와 승인 단계를 거쳐 적용되고, State 와 잠금은
            여러분의 AWS 계정 안에 남습니다.
          </p>
        </div>
        <p className="hidden font-mono text-xs text-rail-label lg:block">Self-hosted · OpenTofu · TFC 호환 API</p>
      </section>

      <section className="flex flex-1 items-center justify-center px-6 py-12 lg:flex-[1_1_420px]">
        <div className="flex w-full max-w-[380px] flex-col gap-6">
          {children}
          <p className="border-t border-line-soft pt-[18px] text-[12.5px] text-muted-foreground dark:border-border">
            CLI에서는{' '}
            <code className="rounded bg-background px-1.5 py-px font-mono text-foreground">tofu login {host}</code>
          </p>
        </div>
      </section>
    </div>
  )
}
