import api from './api'
import type { ApproveRunResponse, AttributeChange, ResourceChange, Run, RunApproval } from '@/types'

const PLAN_JSON_START = '___PLAN_JSON_START___'
const PLAN_JSON_END = '___PLAN_JSON_END___'

type PlanJsonChange = {
  address?: string
  type?: string
  name?: string
  change?: {
    actions?: string[]
    before?: Record<string, unknown> | null
    after?: Record<string, unknown> | null
    after_unknown?: Record<string, unknown> | null
    before_sensitive?: unknown
    after_sensitive?: unknown
  }
}

function actionOf(actions: string[]): ResourceChange['action'] {
  if (arrEq(actions, ['no-op']) || arrEq(actions, ['read'])) return 'no-op'
  if (arrEq(actions, ['create'])) return 'create'
  if (arrEq(actions, ['update'])) return 'update'
  if (arrEq(actions, ['delete'])) return 'delete'
  if (actions.includes('delete') && actions.includes('create')) return 'replace'
  return 'update'
}

/** *_sensitive 는 값과 같은 모양에 민감한 칸만 true 다. 값 전체가 민감하거나 안쪽 어딘가가 민감하면 속성을 통째로 가린다. */
function hasSensitive(sens: unknown): boolean {
  if (sens === true) return true
  if (sens && typeof sens === 'object') return Object.values(sens).some(hasSensitive)
  return false
}

function sensitiveAt(sens: unknown, key: string): boolean {
  return sens === true || (!!sens && typeof sens === 'object' && hasSensitive((sens as Record<string, unknown>)[key]))
}

/** resource_changes · resource_drift 항목 하나 (둘은 같은 구조다) */
function toResourceChange(rc: PlanJsonChange, action: ResourceChange['action']): ResourceChange {
  const change = rc.change ?? {}
  const before = change.before ?? {}
  const after = change.after ?? {}
  const afterUnknown = change.after_unknown ?? {}
  const attrChanges: AttributeChange[] = []
  for (const key of new Set([...Object.keys(before), ...Object.keys(after)])) {
    const computed = afterUnknown[key] === true
    const oldVal = before[key]
    const newVal = computed ? '(known after apply)' : after[key]
    if (computed || JSON.stringify(oldVal) !== JSON.stringify(newVal)) {
      attrChanges.push({
        attribute: key,
        old_value: oldVal,
        new_value: newVal,
        is_sensitive: sensitiveAt(change.before_sensitive, key) || sensitiveAt(change.after_sensitive, key),
        is_computed: computed,
      })
    }
  }
  return { address: rc.address ?? '', type: rc.type ?? '', name: rc.name ?? '', action, attribute_changes: attrChanges }
}

/** plan JSON(tofu show -json)에서 리소스 변경과 드리프트(resource_drift: 저장된 state 와 refresh 한 실제 리소스의 차이)를 뽑는다 */
export function parsePlanJson(jsonStr: string): { resources: ResourceChange[]; drift: ResourceChange[]; add: number; chg: number; des: number; hasOutputChanges: boolean } | null {
  try {
    const plan = JSON.parse(jsonStr)
    const rcs = plan?.resource_changes
    if (!Array.isArray(rcs) && !plan?.output_changes) return null

    const resources: ResourceChange[] = []
    let add = 0, chg = 0, des = 0

    for (const rc of (rcs ?? []) as PlanJsonChange[]) {
      const action = actionOf(rc.change?.actions ?? [])
      if (action === 'create') add++
      else if (action === 'update') chg++
      else if (action === 'delete') des++
      else if (action === 'replace') { add++; des++ }
      if (action !== 'no-op') resources.push(toResourceChange(rc, action))
    }

    const drift: ResourceChange[] = []
    for (const rc of (Array.isArray(plan?.resource_drift) ? plan.resource_drift : []) as PlanJsonChange[]) {
      const action = actionOf(rc.change?.actions ?? [])
      if (action !== 'no-op') drift.push(toResourceChange(rc, action))
    }

    // output_changes 감지
    let hasOutputChanges = false
    const outputChanges = plan?.output_changes
    if (outputChanges && typeof outputChanges === 'object') {
      for (const key of Object.keys(outputChanges)) {
        const oc = outputChanges[key]
        const actions: string[] = oc?.actions ?? []
        if (actions.length > 0 && !arrEq(actions, ['no-op'])) {
          hasOutputChanges = true
          break
        }
      }
    }

    return { resources, drift, add, chg, des, hasOutputChanges }
  } catch { return null }
}

function arrEq(a: string[], b: string[]) { return a.length === b.length && a.every((v, i) => v === b[i]) }

/** 백엔드 응답의 resources_to_add/change/destroy를 plan_summary로 변환 */
function mapRun(raw: unknown): Run {
  const obj = raw as Record<string, unknown>
  const run = raw as unknown as Run
  if (!run.plan_summary) {
    const add = (obj.resources_to_add as number) ?? 0
    const chg = (obj.resources_to_change as number) ?? 0
    const des = (obj.resources_to_destroy as number) ?? 0

    // plan_output에서 plan JSON 블록 파싱 시도 (리소스 상세 포함)
    if (typeof obj.plan_output === 'string' && obj.plan_output) {
      const startIdx = obj.plan_output.indexOf(PLAN_JSON_START)
      if (startIdx !== -1) {
        const endIdx = obj.plan_output.indexOf(PLAN_JSON_END, startIdx)
        const jsonStr = endIdx !== -1
          ? obj.plan_output.slice(startIdx + PLAN_JSON_START.length, endIdx).trim()
          : obj.plan_output.slice(startIdx + PLAN_JSON_START.length).trim()
        const parsed = parsePlanJson(jsonStr)
        if (parsed) {
          run.plan_summary = {
            additions: parsed.add || add,
            changes: parsed.chg || chg,
            destructions: parsed.des || des,
            resources: parsed.resources,
            drift: parsed.drift,
            has_output_changes: parsed.hasOutputChanges,
          }
          return run
        }
      }

      // JSON 파싱 실패 또는 JSON 블록 없음 → 텍스트에서 카운트 파싱
      const m = obj.plan_output.match(/Plan:\s+(\d+)\s+to add,\s+(\d+)\s+to change,\s+(\d+)\s+to destroy/)
      if (m) {
        // "Changes to Outputs:" 텍스트 감지
        const hasOutputChanges = /Changes to Outputs:/.test(obj.plan_output)
        run.plan_summary = {
          additions: parseInt(m[1], 10),
          changes: parseInt(m[2], 10),
          destructions: parseInt(m[3], 10),
          has_output_changes: hasOutputChanges,
        }
        return run
      }

      // Plan summary 라인 없지만 "Changes to Outputs:" 감지
      if (/Changes to Outputs:/.test(obj.plan_output)) {
        run.plan_summary = { additions: add, changes: chg, destructions: des, has_output_changes: true }
        return run
      }
    }

    if ('resources_to_add' in obj || 'resources_to_change' in obj || 'resources_to_destroy' in obj) {
      run.plan_summary = { additions: add, changes: chg, destructions: des }
    }
  }
  return run
}

export const runApi = {
  list: (params?: { workspace_id?: string; status?: string; limit?: number; offset?: number }) =>
    api.get<{ runs: Run[]; total: number }>('/v1/runs', { params }).then(res => {
      res.data.runs = (res.data.runs ?? []).map(r => mapRun(r))
      return res
    }),

  get: (id: string) =>
    api.get<Run>(`/v1/runs/${id}`).then(res => {
      res.data = mapRun(res.data)
      return res
    }),

  create: (data: { workspace_id: string; operation: 'plan' | 'apply' | 'destroy'; target_resources?: string[] }) =>
    api.post<Run>('/v1/runs', data),

  cancel: (id: string) => api.post(`/v1/runs/${id}/cancel`),

  /** 승인. 승인 필수 워크스페이스에서 표가 모자라면 202 + approved=false */
  approve: (id: string) => api.post<ApproveRunResponse>(`/v1/runs/${id}/approve`),

  /** 이 Run 에 승인한 사람들 */
  approvals: (id: string) => api.get<{ approvals: RunApproval[] }>(`/v1/runs/${id}/approvals`),

  discard: (id: string) => api.post(`/v1/runs/${id}/discard`),

  getLogs: (id: string) =>
    api.get<{ logs: string; stdout?: string; stderr?: string; status?: string }>(
      `/v1/runs/${id}/logs`,
    ),

  debugPlan: (id: string) =>
    api.get(`/v1/runs/${id}/debug-plan`),

  getQueueStatus: () =>
    api.get<{
      active_runs: string[]
      active_count: number
      total_queued: number
      max_concurrent: number
      workspace_queues: Record<string, string[]>
      pending_workspaces: Record<string, string>
    }>('/v1/runs/queue/status'),

  resetActiveRuns: () =>
    api.delete<{ detail: string; removed_count: number }>('/v1/runs/queue/active'),

  cancelAllRuns: () =>
    api.post<{
      detail: string
      cancelled_count: number
      cleaned_pods: number
      purged_messages: number
      reset_active: number
    }>('/v1/runs/queue/cancel-all'),
}
