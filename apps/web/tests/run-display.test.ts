/**
 * Run 상태 언어 · 표시 도우미
 * 5단계 레일, Apply 단계 판단, 단계 설명, 트리거 · 작업 이름, 확인이 필요한 Run, 워크스페이스 출처
 */
import { describe, it, expect } from 'vitest'
import { RUN_STATUS_META, railStages } from '../src/lib/run-status'
import {
  attentionRuns, cancelledAt, changeCounts, flowLabel, formatElapsed, formatSeconds, hasCommitTitle, inApplyPhase,
  latestDecision, operationLabel, parsePolicyResult, runOutcome, runStages, runStatusLabel, runTitle, serverTime,
  stageNotes, triggerLabel,
} from '../src/lib/run-display'
import { repoLabel, workspaceSource } from '../src/lib/workspace-display'
import type { Run, RunStatus } from '../src/types'

function run(overrides: Partial<Run> = {}): Run {
  return {
    id: 'run-1',
    workspace_id: 'ws-1',
    operation: 'plan',
    status: 'completed',
    triggered_by: 'ui',
    created_at: '2024-01-10T12:00:00Z',
    ...overrides,
  }
}

describe('RUN_STATUS_META', () => {
  it('names every status in Korean', () => {
    const statuses: RunStatus[] = ['queued', 'pending', 'running', 'needs_confirmation', 'applying', 'completed', 'policy_blocked', 'failed', 'cancelled']
    for (const s of statuses) expect(RUN_STATUS_META[s].label).toMatch(/[가-힣]/)
    expect(RUN_STATUS_META.needs_confirmation.label).toBe('승인 대기')
    expect(RUN_STATUS_META.policy_blocked.tone).toBe('policy')
  })
})

describe('railStages', () => {
  const current = (states: string[]) => states.indexOf('current')

  it('puts queued runs on the first stage', () => {
    expect(current(railStages('queued', 'plan'))).toBe(0)
  })

  it('puts a running plan on Plan and a running apply on Apply', () => {
    expect(current(railStages('running', 'plan'))).toBe(1)
    expect(current(railStages('running', 'apply'))).toBe(4)
    expect(current(railStages('running', 'plan', true))).toBe(4)
  })

  it('treats destroy as plan-then-apply, not as a direct apply', () => {
    expect(current(railStages('running', 'destroy'))).toBe(1)
    expect(current(railStages('needs_confirmation', 'destroy'))).toBe(3)
  })

  it('maps policy block, approval and applying to their stages', () => {
    expect(current(railStages('policy_blocked', 'plan'))).toBe(2)
    expect(current(railStages('needs_confirmation', 'plan'))).toBe(3)
    expect(current(railStages('applying', 'plan'))).toBe(4)
  })

  it('places a failure on Plan unless apply had started', () => {
    expect(current(railStages('failed', 'plan'))).toBe(1)
    expect(current(railStages('failed', 'plan', true))).toBe(4)
  })

  it('leaves approval and apply pending for a plan that finished without applying', () => {
    expect(railStages('completed', 'plan')).toEqual(['done', 'done', 'done', 'pending', 'pending'])
    expect(railStages('completed', 'plan', true)).toEqual(['done', 'done', 'done', 'done', 'done'])
  })
})

describe('inApplyPhase', () => {
  it('is true once apply output exists or plan output is kept while running', () => {
    expect(inApplyPhase(run({ status: 'completed', apply_output: 'Apply complete!' }))).toBe(true)
    expect(inApplyPhase(run({ status: 'running', plan_output: 'Plan: 1 to add' }))).toBe(true)
    expect(inApplyPhase(run({ status: 'applying' }))).toBe(true)
  })

  it('is false for a plan that is still planning or only planned', () => {
    expect(inApplyPhase(run({ status: 'running' }))).toBe(false)
    expect(inApplyPhase(run({ status: 'completed', plan_output: 'No changes.' }))).toBe(false)
  })
})

describe('stageNotes', () => {
  it('shows queue time and plan duration for a finished plan', () => {
    const r = run({ started_at: '2024-01-10T12:00:04Z', completed_at: '2024-01-10T12:02:16Z', policy_status: 'warned' })
    const notes = stageNotes(r, railStages(r.status, r.operation))
    // Apply 없이 끝난 Plan: 승인·Apply 는 필요 없었다
    expect(notes).toEqual(['4s', '2m 12s', '경고', '필요 없음', '필요 없음'])
  })

  it('asks for approval while waiting', () => {
    const r = run({ status: 'needs_confirmation', policy_status: 'passed' })
    const notes = stageNotes(r, railStages(r.status, r.operation))
    expect(notes[2]).toBe('통과')
    expect(notes[3]).toBe('승인 필요')
  })

  it('shows plan and apply durations from the phase times of an applied run', () => {
    const r = run({
      status: 'completed',
      started_at: '2024-01-10T12:00:04Z',
      plan_finished_at: '2024-01-10T12:02:16Z',
      apply_started_at: '2024-01-10T12:10:00Z',
      completed_at: '2024-01-10T12:11:30Z',
      apply_output: 'Apply complete!',
      policy_status: 'passed',
    })
    const notes = stageNotes(r, railStages(r.status, r.operation, true))
    expect(notes[1]).toBe('2m 12s')
    expect(notes[4]).toBe('1m 30s')
  })

  it('reads server times without a timezone as UTC', () => {
    expect(serverTime('2024-01-10T12:00:00')).toBe(Date.parse('2024-01-10T12:00:00Z'))
  })
})

describe('formatting', () => {
  it('formats seconds like the CLI', () => {
    expect(formatSeconds(4)).toBe('4s')
    expect(formatSeconds(132)).toBe('2m 12s')
    expect(formatSeconds(3900)).toBe('1h 5m')
    expect(formatSeconds(null)).toBe('—')
  })

  it('formats elapsed minutes in Korean', () => {
    expect(formatElapsed(30_000)).toBe('1분 미만')
    expect(formatElapsed(12 * 60_000)).toBe('12분')
    expect(formatElapsed(65 * 60_000)).toBe('1시간 5분')
  })
})

describe('labels', () => {
  it('names operations', () => {
    expect(operationLabel(run({ operation: 'plan' }))).toBe('Plan')
    expect(operationLabel(run({ operation: 'plan', is_speculative: true }))).toBe('Speculative Plan')
    expect(operationLabel(run({ operation: 'destroy' }))).toBe('Destroy')
  })

  it('describes the flow next to the status', () => {
    expect(flowLabel(run({ operation: 'plan' }))).toBe('Plan → Apply')
    expect(flowLabel(run({ operation: 'destroy' }))).toBe('Destroy Plan → Destroy')
    expect(flowLabel(run({ is_speculative: true }))).toBe('Speculative Plan · Apply 없음')
  })

  it('names the trigger with the VCS user or PR', () => {
    const meta = { commit_sha: 'abc', commit_message: 'm', sender_username: 'jlee' }
    expect(triggerLabel(run({ triggered_by: 'ui' }))).toBe('UI')
    expect(triggerLabel(run({ triggered_by: 'vcs', vcs_metadata: meta }))).toBe('VCS · jlee')
    expect(triggerLabel(run({ triggered_by: 'vcs', vcs_metadata: { ...meta, pr_number: 218 } }))).toBe('PR #218')
  })

  it('uses the first commit line as the title', () => {
    const meta = { commit_sha: 'abc', commit_message: 'feat: bump nodes\n\nlong body', sender_username: 'jlee' }
    expect(runTitle(run({ vcs_metadata: meta }))).toBe('feat: bump nodes')
    expect(runTitle(run({ operation: 'apply' }))).toBe('Apply')
  })
})

describe('parsePolicyResult', () => {
  it('parses JSON and ignores broken values', () => {
    expect(parsePolicyResult('{"status":"passed","evaluated":3,"violations":[]}')?.evaluated).toBe(3)
    expect(parsePolicyResult('{not json')).toBeNull()
    expect(parsePolicyResult(null)).toBeNull()
  })
})

describe('attentionRuns', () => {
  const now = Date.parse('2024-01-10T12:00:00Z')

  it('keeps approval, policy block and failures from the last 24 hours, oldest first', () => {
    const list = [
      run({ id: 'ok', status: 'completed' }),
      run({ id: 'wait', status: 'needs_confirmation', created_at: '2024-01-10T11:00:00Z' }),
      run({ id: 'blocked', status: 'policy_blocked', created_at: '2024-01-10T10:00:00Z' }),
      run({ id: 'fail-new', status: 'failed', created_at: '2024-01-10T09:00:00Z' }),
      run({ id: 'fail-old', status: 'failed', created_at: '2024-01-08T09:00:00Z' }),
    ]
    expect(attentionRuns(list, now).map((r) => r.id)).toEqual(['fail-new', 'blocked', 'wait'])
  })
})

describe('workspace source', () => {
  it('shortens repository URLs', () => {
    expect(repoLabel('https://github.com/org/infra-live.git')).toBe('org/infra-live')
    expect(repoLabel('git@github.com:org/infra-live.git')).toBe('org/infra-live')
  })

  it('joins repo, directory and branch, or says it runs from the CLI', () => {
    expect(workspaceSource({ vcs_repo_url: 'https://github.com/org/repo', working_directory: 'stacks/eks', vcs_branch: 'main' }))
      .toBe('org/repo · stacks/eks · main')
    expect(workspaceSource({ vcs_repo_url: '' })).toBe('CLI 기반 · VCS 연결 없음')
  })
})


describe('취소된 Run: 어디서 멈췄는가', () => {
  it('큐에서 · Plan 중 · 승인 단계(폐기) · Apply 중 취소를 가른다', () => {
    expect(cancelledAt(run({ status: 'cancelled', started_at: null }))).toBe(0)
    expect(cancelledAt(run({ status: 'cancelled', started_at: '2024-01-10T12:00:00Z' }))).toBe(1)
    expect(cancelledAt(run({ status: 'cancelled', started_at: '2024-01-10T12:00:00Z', plan_finished_at: '2024-01-10T12:02:00Z' }))).toBe(3)
    expect(cancelledAt(run({ status: 'cancelled', apply_started_at: '2024-01-10T12:03:00Z' }))).toBe(4)
  })

  it('승인 단계에서 멈춘 Run 만 폐기됨, 나머지는 취소됨', () => {
    expect(runStatusLabel(run({ status: 'cancelled', plan_finished_at: '2024-01-10T12:02:00Z' }))).toBe('폐기됨')
    expect(runStatusLabel(run({ status: 'cancelled', started_at: null }))).toBe('취소됨')
    expect(runStatusLabel(run({ status: 'failed' }))).toBe('실패')
  })

  it('레일은 멈춘 단계에서 끝난다', () => {
    expect(runStages(run({ status: 'cancelled', started_at: null }))).toEqual(['current', 'pending', 'pending', 'pending', 'pending'])
    expect(runStages(run({ status: 'cancelled', started_at: '2024-01-10T12:00:00Z' }))[1]).toBe('current')
  })
})

describe('Run 제목: 무엇을 해서 어떻게 됐는지', () => {
  const summary = (additions: number, changes: number, destructions: number) => ({ additions, changes, destructions })

  it('바뀌는 리소스 수를 적는다', () => {
    expect(changeCounts(summary(2, 0, 3))).toBe('추가 2 · 삭제 3')
    expect(changeCounts(summary(0, 0, 0))).toBe('변경 없음')
    expect(changeCounts(null)).toBeNull()
  })

  it('승인 뒤 같은 Run 으로 적용했으면 Apply·Destroy 로 부른다', () => {
    expect(runOutcome(run({ status: 'completed', apply_output: 'ok', plan_summary: summary(0, 0, 3) }))).toBe('Apply · 삭제 3')
    expect(runOutcome(run({ operation: 'destroy', status: 'completed', apply_output: 'ok', plan_summary: summary(0, 0, 6) }))).toBe('Destroy · 삭제 6')
    expect(runOutcome(run({ status: 'completed', plan_summary: summary(0, 0, 0) }))).toBe('Plan · 변경 없음')
  })

  it('실패 · 취소 · 폐기를 제목에서 말한다', () => {
    expect(runOutcome(run({ status: 'failed' }))).toBe('Plan 실패')
    expect(runOutcome(run({ status: 'failed', apply_output: 'boom' }))).toBe('Apply 실패')
    expect(runOutcome(run({ status: 'cancelled', plan_finished_at: '2024-01-10T12:02:00Z' }))).toBe('Plan 폐기')
    expect(runOutcome(run({ status: 'cancelled', started_at: null }))).toBe('Plan 취소')
  })

  it('커밋 메시지가 있으면 그것이 제목이다', () => {
    const vcs = run({ vcs_metadata: { commit_message: 'IAM 정리\n본문' } as Run['vcs_metadata'] })
    expect(runTitle(vcs)).toBe('IAM 정리')
    expect(hasCommitTitle(vcs)).toBe(true)
    expect(hasCommitTitle(run())).toBe(false)
  })
})

describe('승인 단계의 결정', () => {
  it('가장 최근의 승인·폐기를 고른다', () => {
    const a = (who: string, status: 'approved' | 'rejected' | 'pending', at: string) =>
      ({ id: who, run_id: 'run-1', approver_id: who, status, responded_at: at })
    expect(latestDecision([a('alice', 'approved', '2024-01-10T12:00:00Z'), a('bob', 'rejected', '2024-01-10T12:05:00Z')]))
      .toEqual({ kind: 'rejected', who: 'bob', at: '2024-01-10T12:05:00Z' })
    expect(latestDecision([a('carol', 'pending', '2024-01-10T12:00:00Z')])).toBeNull()
  })
})
