/**
 * 프로젝트 변수 · 정책 · 설정 탭
 * 모의 응답은 서버 모양을 따른다:
 * - 변수 → VariableResponse {id, key, value, category, variable_type, sensitive, scope, scope_id, ...} (hcl 필드 없음)
 * - 붙인 정책 → ProjectPolicyListResponse {items, total}, 실제 적용 → EffectivePoliciesResponse {policies, total}
 * - 정책 카탈로그 → list[PolicyResponse]
 * - 프로젝트 수정 → ProjectResponse (description 없음), 삭제 409 는 워크스페이스가 남았을 때
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import type { Project, Variable } from '../src/types'

globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver

const mockToast = vi.fn()
vi.mock('@/hooks/use-toast', () => ({ useToast: () => ({ toast: mockToast }) }))
const auth = { role: 'administrator' }
vi.mock('@/contexts/OsiAuthContext', () => ({
  useOsiAuth: () => ({ userRole: auth.role, hasPermission: () => auth.role === 'administrator' }),
}))

const variables: Variable[] = [
  { id: 'v-1', key: 'region', value: 'ap-northeast-2', category: 'terraform', variable_type: 'string', sensitive: false, hcl: false },
  { id: 'v-2', key: 'tags', value: '{ team = "platform" }', category: 'terraform', variable_type: 'hcl', sensitive: false, hcl: false },
]
const createVariable = vi.fn()
const updateVariable = vi.fn()
const deleteVariable = vi.fn()
vi.mock('@/hooks/useProjectVariables', () => ({
  useProjectVariables: () => ({ variables, loading: false, error: null, deleting: false, createVariable, updateVariable, deleteVariable }),
}))

const listPolicies = vi.fn()
const listEffectivePolicies = vi.fn()
const attachPolicy = vi.fn()
const detachPolicy = vi.fn()
const update = vi.fn()
const del = vi.fn()
vi.mock('@/services/project-api', () => ({
  projectApi: {
    listPolicies: (...a: unknown[]) => listPolicies(...a),
    listEffectivePolicies: (...a: unknown[]) => listEffectivePolicies(...a),
    attachPolicy: (...a: unknown[]) => attachPolicy(...a),
    detachPolicy: (...a: unknown[]) => detachPolicy(...a),
    update: (...a: unknown[]) => update(...a),
    delete: (...a: unknown[]) => del(...a),
  },
}))
const getPolicies = vi.fn()
vi.mock('@/services/admin-api', () => ({ adminApi: { getPolicies: (...a: unknown[]) => getPolicies(...a) } }))

import { ProjectVariablesTab } from '../src/components/project/ProjectVariablesTab'
import { ProjectPoliciesTab } from '../src/components/project/ProjectPoliciesTab'
import { ProjectSettingsTab } from '../src/components/project/ProjectSettingsTab'

const policy = (over: Record<string, unknown>) => ({
  id: 'pol', organization_id: 'org-1', name: 'p', description: '', rego: '', enforcement_level: 'mandatory',
  scope: 'project', enabled: true, created_by: 'owen', created_at: '', updated_at: null, ...over,
})

const project: Project = {
  id: 'prj-1', organization_id: 'org-1', name: 'platform-core', default_role_arn: null, tags: ['prod'],
  workspace_count: 2, team_count: 1, created_at: '', updated_at: '',
}

function axiosError(status: number, detail: unknown) {
  return Object.assign(new Error(`status ${status}`), { response: { status, data: { detail } } })
}

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'administrator'
})

describe('ProjectVariablesTab', () => {
  it('shows HCL from the server type and creates with variable_type', async () => {
    createVariable.mockResolvedValue({})
    render(<ProjectVariablesTab projectId="prj-1" />)
    const rows = within(screen.getByRole('region', { name: /프로젝트 변수 2/ })).getAllByRole('row').slice(1)
    expect(rows[1].textContent).toContain('HCL')
    fireEvent.click(screen.getByRole('button', { name: /변수 추가/ }))
    fireEvent.change(screen.getByLabelText('키'), { target: { value: 'TF_LOG' } })
    fireEvent.click(screen.getByRole('radio', { name: '환경 변수' }))
    fireEvent.click(screen.getByRole('button', { name: '추가' }))
    await waitFor(() =>
      expect(createVariable).toHaveBeenCalledWith({ key: 'TF_LOG', value: '', category: 'env', variable_type: 'string', sensitive: false }),
    )
  })

  it('keeps an HCL variable HCL when editing', async () => {
    updateVariable.mockResolvedValue({})
    render(<ProjectVariablesTab projectId="prj-1" />)
    fireEvent.click(screen.getByRole('button', { name: 'tags 편집' }))
    fireEvent.click(await screen.findByRole('button', { name: '저장' }))
    await waitFor(() => expect(updateVariable).toHaveBeenCalledWith('v-2', expect.objectContaining({ variable_type: 'hcl' })))
  })
})

describe('ProjectPoliciesTab', () => {
  beforeEach(() => {
    listPolicies.mockResolvedValue({ data: { items: [policy({ id: 'pol-1', name: 'eks-version-pin' })], total: 1 } })
    listEffectivePolicies.mockResolvedValue({
      data: { policies: [policy({ id: 'pol-1', name: 'eks-version-pin' }), policy({ id: 'pol-org', name: 'require-tags', scope: 'organization' })], total: 2 },
    })
    getPolicies.mockResolvedValue({ data: [policy({ id: 'pol-1', name: 'eks-version-pin' }), policy({ id: 'pol-2', name: 'restrict-instance-types', enforcement_level: 'advisory' }), policy({ id: 'pol-org', name: 'require-tags', scope: 'organization' })] })
    attachPolicy.mockResolvedValue({})
  })

  it('lists attached and organization-wide policies and attaches a project policy', async () => {
    render(<ProjectPoliciesTab projectId="prj-1" />)
    expect(await screen.findByText('eks-version-pin')).toBeDefined()
    expect(within(screen.getByRole('region', { name: /조직 전체 정책 1/ })).getByText('require-tags')).toBeDefined()
    const select = screen.getByLabelText('정책 붙이기') as HTMLSelectElement
    await waitFor(() => expect(Array.from(select.options).map((o) => o.value)).toEqual(['', 'pol-2']))
    fireEvent.change(select, { target: { value: 'pol-2' } })
    fireEvent.click(screen.getByRole('button', { name: '붙이기' }))
    await waitFor(() => expect(attachPolicy).toHaveBeenCalledWith('prj-1', 'pol-2'))
  })

  it('is read-only for viewers', async () => {
    auth.role = 'viewer'
    render(<ProjectPoliciesTab projectId="prj-1" />)
    expect(await screen.findByText('eks-version-pin')).toBeDefined()
    expect(screen.queryByLabelText('정책 붙이기')).toBeNull()
    expect(screen.queryByRole('button', { name: /떼기/ })).toBeNull()
    expect(getPolicies).not.toHaveBeenCalled()
  })
})

describe('ProjectSettingsTab', () => {
  function renderSettings(onSaved = vi.fn()) {
    render(
      <MemoryRouter>
        <ProjectSettingsTab project={project} onSaved={onSaved} />
      </MemoryRouter>,
    )
    return onSaved
  }

  it('saves name, default role and tags (the fields the server keeps)', async () => {
    update.mockResolvedValue({ data: { ...project, default_role_arn: 'arn:aws:iam::1:role/x', tags: ['prod', 'eks'] } })
    const onSaved = renderSettings()
    fireEvent.change(screen.getByLabelText('기본 AWS 역할 (ARN)'), { target: { value: 'arn:aws:iam::1:role/x' } })
    fireEvent.change(screen.getByLabelText('태그'), { target: { value: 'prod, eks' } })
    fireEvent.click(screen.getByRole('button', { name: '변경 사항 저장' }))
    await waitFor(() =>
      expect(update).toHaveBeenCalledWith('prj-1', { name: 'platform-core', default_role_arn: 'arn:aws:iam::1:role/x', tags: ['prod', 'eks'] }),
    )
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith(expect.objectContaining({ tags: ['prod', 'eks'] })))
    expect(screen.queryByLabelText('설명')).toBeNull()
  })

  it('explains why a project with workspaces cannot be deleted (409)', async () => {
    del.mockRejectedValue(axiosError(409, 'Cannot delete project: 2 workspace(s) still attached'))
    renderSettings()
    fireEvent.click(screen.getByRole('button', { name: '프로젝트 삭제' }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '삭제' }))
    expect((await screen.findByRole('alert')).textContent).toBe('워크스페이스가 남아 있어 삭제할 수 없습니다. 먼저 워크스페이스를 옮기거나 지우세요.')
  })
})
