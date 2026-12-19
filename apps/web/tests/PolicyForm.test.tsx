/**
 * 정책 편집기: 적용 수준 · 범위 · 프로젝트 선택 · Rego · 저장 오류(400 Rego, 409 이름) · 삭제
 * 모의 응답은 서버 모양을 따른다:
 * - 정책 → PolicyResponse {id, organization_id, name, description, rego, enforcement_level, scope, enabled, created_by, created_at, updated_at}
 * - 부착 프로젝트 → PolicyProjectsResponse {items: [{project_id, project_name}], total}
 * - 프로젝트 목록 → ProjectListResponse {items: [ProjectResponse], total} (description 없음)
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'

globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver

const mockToast = vi.fn()
vi.mock('@/hooks/use-toast', () => ({ useToast: () => ({ toast: mockToast }) }))

const policy = {
  id: 'pol-1',
  organization_id: 'org-1',
  name: 'no-public-ingress',
  description: '0.0.0.0/0 인바운드 금지',
  rego: 'package osi.policy\n',
  enforcement_level: 'mandatory',
  scope: 'project',
  enabled: true,
  created_by: 'owen',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: null,
}
const createPolicy = vi.fn()
const updatePolicy = vi.fn()
const deletePolicy = vi.fn()
const getPolicy = vi.fn()
vi.mock('@/hooks/usePolicies', () => ({
  usePolicies: () => ({ createPolicy, updatePolicy, deletePolicy, getPolicy, saving: false, deleting: false }),
}))

const getPolicyProjects = vi.fn()
const setPolicyProjects = vi.fn()
vi.mock('@/services/admin-api', () => ({
  adminApi: {
    getPolicyProjects: (...a: unknown[]) => getPolicyProjects(...a),
    setPolicyProjects: (...a: unknown[]) => setPolicyProjects(...a),
  },
}))
vi.mock('@/services/project-api', () => ({
  projectApi: {
    list: vi.fn().mockResolvedValue({
      data: {
        total: 2,
        items: [
          { id: 'p-1', name: 'platform-core', organization_id: 'org-1', default_role_arn: null, tags: [], workspace_count: 3, team_count: 1, created_at: '', updated_at: '' },
          { id: 'p-2', name: 'edge-network', organization_id: 'org-1', default_role_arn: null, tags: [], workspace_count: 1, team_count: 1, created_at: '', updated_at: '' },
        ],
      },
    }),
  },
}))
vi.mock('../src/components/settings/RegoEditor', () => ({
  RegoEditor: ({ value, onChange }: { value: string; onChange: (v: string) => void }) => (
    <textarea aria-label="Rego 코드" value={value} onChange={(e) => onChange(e.target.value)} />
  ),
}))

import { PolicyForm } from '../src/components/settings/PolicyForm'

function axiosError(status: number, detail: unknown) {
  return Object.assign(new Error(`status ${status}`), { response: { status, data: { detail } } })
}

beforeEach(() => {
  vi.clearAllMocks()
  getPolicy.mockResolvedValue(policy)
  getPolicyProjects.mockResolvedValue({ data: { items: [{ project_id: 'p-1', project_name: 'platform-core' }], total: 1 } })
  setPolicyProjects.mockResolvedValue({ data: { items: [], total: 0 } })
})

describe('PolicyForm', () => {
  it('loads a policy with its projects and saves the changes', async () => {
    updatePolicy.mockResolvedValue(policy)
    const onBack = vi.fn()
    render(<PolicyForm policyId="pol-1" onBack={onBack} />)
    expect(await screen.findByDisplayValue('no-public-ingress')).toBeDefined()
    const projects = await screen.findByRole('group', { name: '적용할 프로젝트' })
    await waitFor(() => expect((within(projects).getByLabelText('platform-core') as HTMLInputElement).checked).toBe(true))

    fireEvent.click(screen.getByRole('radio', { name: '권고 — 경고만' }))
    fireEvent.click(within(projects).getByLabelText('edge-network'))
    fireEvent.click(screen.getByRole('button', { name: '저장' }))

    await waitFor(() =>
      expect(updatePolicy).toHaveBeenCalledWith('pol-1', expect.objectContaining({ enforcement_level: 'advisory', scope: 'project' })),
    )
    await waitFor(() => expect(setPolicyProjects).toHaveBeenCalledWith('pol-1', ['p-1', 'p-2']))
    await waitFor(() => expect(onBack).toHaveBeenCalled())
  })

  it('hides project selection for an organization-wide policy', async () => {
    render(<PolicyForm onBack={vi.fn()} />)
    fireEvent.click(screen.getByRole('radio', { name: '조직 전체' }))
    expect(screen.queryByRole('group', { name: '적용할 프로젝트' })).toBeNull()
  })

  it('shows the engine message under the Rego when validation fails (400)', async () => {
    createPolicy.mockRejectedValue(axiosError(400, 'rego_parse_error: unexpected token'))
    render(<PolicyForm onBack={vi.fn()} />)
    fireEvent.change(screen.getByLabelText('이름 *'), { target: { value: 'bad' } })
    fireEvent.click(screen.getByRole('button', { name: '만들기' }))
    expect((await screen.findByRole('alert')).textContent).toBe('rego_parse_error: unexpected token')
  })

  it('marks a duplicate name (409)', async () => {
    createPolicy.mockRejectedValue(axiosError(409, '이미 사용 중인 이름입니다.'))
    render(<PolicyForm onBack={vi.fn()} />)
    fireEvent.change(screen.getByLabelText('이름 *'), { target: { value: 'dup' } })
    fireEvent.click(screen.getByRole('button', { name: '만들기' }))
    expect(await screen.findByText('이미 사용 중인 이름입니다.')).toBeDefined()
  })

  it('deletes after confirming', async () => {
    deletePolicy.mockResolvedValue(undefined)
    const onBack = vi.fn()
    render(<PolicyForm policyId="pol-1" onBack={onBack} />)
    await screen.findByDisplayValue('no-public-ingress')
    fireEvent.click(screen.getByRole('button', { name: '삭제' }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '삭제' }))
    await waitFor(() => expect(deletePolicy).toHaveBeenCalledWith('pol-1'))
    await waitFor(() => expect(onBack).toHaveBeenCalled())
  })
})
