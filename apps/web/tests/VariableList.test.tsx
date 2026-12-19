/**
 * Unit tests for VariableList
 * Requirements: 7.1–7.6 (변수 탭 프론트엔드 API 연동)
 *
 * 1. 변수 목록 표시 (key, category badge, sensitive badge)
 * 2. 로딩 중 Skeleton 표시
 * 3. 에러 메시지 표시
 * 4. 빈 목록 안내 메시지
 * 5. 변수 생성 시 API 호출 및 목록 갱신
 * 6. 변수 삭제 시 확인 다이얼로그 및 API 호출
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import type { Variable } from '@/types'

// Radix UI Switch uses ResizeObserver which is not available in jsdom
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown

/* ── mocks ─────────────────────────────────────────────── */

const mockCreateVariable = vi.fn()
const mockDeleteVariable = vi.fn()

let hookReturn: Record<string, unknown>

vi.mock('@/hooks/useVariables', () => ({
  useVariables: () => hookReturn,
}))

const mockToast = vi.fn()

vi.mock('@/hooks/use-toast', () => ({
  useToast: () => ({ toast: mockToast }),
}))

vi.mock('@/hooks/useWorkspacePermissions', () => ({
  useWorkspacePermissions: () => ({
    actions: ['read', 'plan', 'apply'],
    canManageVariables: true,
    loading: false,
  }),
}))

const mockListProjectVariables = vi.fn()
vi.mock('@/services/project-api', () => ({
  projectApi: { listVariables: (...a: unknown[]) => mockListProjectVariables(...a) },
}))

import { VariableList } from '../src/components/workspace/VariableList'

/* ── fixtures ──────────────────────────────────────────── */

const terraformVar: Variable = {
  id: 'var-1',
  key: 'TF_VAR_region',
  value: 'ap-northeast-2',
  category: 'terraform',
  sensitive: false,
  hcl: false,
}

const envVar: Variable = {
  id: 'var-2',
  key: 'AWS_SECRET_KEY',
  value: undefined,
  category: 'env',
  sensitive: true,
  hcl: false,
}

const WORKSPACE_ID = 'ws-test-123'

/* ── helpers ────────────────────────────────────────────── */

function makeHook(overrides: Partial<typeof hookReturn> = {}) {
  return {
    variables: [],
    loading: false,
    error: null,
    saving: false,
    deleting: false,
    refetch: vi.fn(),
    createVariable: mockCreateVariable,
    updateVariable: vi.fn(),
    deleteVariable: mockDeleteVariable,
    ...overrides,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  hookReturn = makeHook()
})

/* ── tests ──────────────────────────────────────────────── */

describe('VariableList - 변수 목록 표시 (Req 7.1)', () => {
  it('renders variable list with key, category badge, and sensitive badge', () => {
    hookReturn = makeHook({ variables: [terraformVar, envVar] })

    render(<VariableList workspaceId={WORKSPACE_ID} />)

    // Keys
    expect(screen.getByText('TF_VAR_region')).toBeDefined()
    expect(screen.getByText('AWS_SECRET_KEY')).toBeDefined()

    // Category badges
    expect(screen.getByText('Terraform')).toBeDefined()
    expect(screen.getByText('환경 변수')).toBeDefined()

    // Sensitive badge (only envVar is sensitive)
    expect(screen.getByText('민감')).toBeDefined()

    // Sensitive value is masked
    expect(screen.getByText('••••••••')).toBeDefined()

    // Non-sensitive value is shown
    expect(screen.getByText('ap-northeast-2')).toBeDefined()
  })
})

describe('VariableList - 로딩 상태 (Req 7.4)', () => {
  it('shows skeleton placeholders while loading', () => {
    hookReturn = makeHook({ loading: true })

    const { container } = render(<VariableList workspaceId={WORKSPACE_ID} />)

    const skeletons = container.querySelectorAll('[class*="animate-pulse"], [data-slot="skeleton"]')
    expect(skeletons.length).toBeGreaterThan(0)
  })

  it('does not show variable list when loading', () => {
    hookReturn = makeHook({ loading: true })

    render(<VariableList workspaceId={WORKSPACE_ID} />)

    expect(screen.queryByText('TF_VAR_region')).toBeNull()
    expect(screen.queryByText('등록된 변수가 없습니다.')).toBeNull()
  })
})

describe('VariableList - 에러 상태 (Req 7.5)', () => {
  it('shows error message on fetch failure', () => {
    hookReturn = makeHook({ error: '변수 목록을 불러올 수 없습니다.' })

    render(<VariableList workspaceId={WORKSPACE_ID} />)

    expect(screen.getByText('변수 목록을 불러올 수 없습니다.')).toBeDefined()
  })
})

describe('VariableList - 빈 목록 (Req 7.1)', () => {
  it('shows empty state when no variables exist', () => {
    hookReturn = makeHook({ variables: [] })

    render(<VariableList workspaceId={WORKSPACE_ID} />)

    expect(screen.getByText('등록된 변수가 없습니다.')).toBeDefined()
  })
})

describe('VariableList - 변수 생성 (Req 7.2, 7.6)', () => {
  it('opens create form and triggers API call on save', async () => {
    hookReturn = makeHook({ variables: [] })
    mockCreateVariable.mockResolvedValue({ id: 'var-new', key: 'NEW_VAR' })

    render(<VariableList workspaceId={WORKSPACE_ID} />)

    // Click "변수 추가" button
    const addBtn = screen.getByRole('button', { name: /변수 추가/ })
    fireEvent.click(addBtn)

    // Fill in the form
    await waitFor(() => {
      expect(screen.getByLabelText('키')).toBeDefined()
    })

    fireEvent.change(screen.getByLabelText('키'), { target: { value: 'NEW_VAR' } })
    fireEvent.change(screen.getByPlaceholderText('변수 값을 입력하세요'), { target: { value: 'new-value' } })

    // Submit the form
    const saveBtn = screen.getByRole('button', { name: '추가' })
    fireEvent.click(saveBtn)

    await waitFor(() => {
      expect(mockCreateVariable).toHaveBeenCalledWith({
        key: 'NEW_VAR',
        value: 'new-value',
        category: 'terraform',
        variable_type: 'string',
        sensitive: false,
      })
    })

    // Toast notification
    await waitFor(() => {
      expect(mockToast).toHaveBeenCalledWith({ title: '변수가 생성되었습니다.' })
    })
  })
})

describe('VariableList - 변수 삭제 (Req 7.3, 7.6)', () => {
  it('opens confirmation dialog and triggers API call on confirm', async () => {
    hookReturn = makeHook({ variables: [terraformVar] })
    mockDeleteVariable.mockResolvedValue(undefined)

    render(<VariableList workspaceId={WORKSPACE_ID} />)

    // Click delete button on the variable row
    const deleteBtn = screen.getByRole('button', { name: 'TF_VAR_region 삭제' })
    fireEvent.click(deleteBtn)

    // Confirmation dialog should appear with the variable key
    await waitFor(() => {
      expect(screen.getByText('변수 삭제')).toBeDefined()
    })
    // Key appears both in the list row and the dialog — use getAllByText
    expect(screen.getAllByText(/TF_VAR_region/).length).toBeGreaterThanOrEqual(2)

    // Confirm deletion
    const confirmBtn = screen.getByRole('button', { name: '삭제' })
    fireEvent.click(confirmBtn)

    await waitFor(() => {
      expect(mockDeleteVariable).toHaveBeenCalledWith('var-1')
    })

    // Toast notification
    await waitFor(() => {
      expect(mockToast).toHaveBeenCalledWith({ title: '변수가 삭제되었습니다.' })
    })
  })
})

describe('VariableList - 변수 종류 · 타입', () => {
  it('creates an HCL environment variable as a sensitive value', async () => {
    mockCreateVariable.mockResolvedValue({ id: 'v', key: 'K' })
    render(<VariableList workspaceId={WORKSPACE_ID} />)
    fireEvent.click(screen.getByRole('button', { name: /변수 추가/ }))
    fireEvent.change(screen.getByLabelText('키'), { target: { value: 'TAGS' } })
    fireEvent.change(screen.getByLabelText('타입'), { target: { value: 'hcl' } })
    fireEvent.click(screen.getByRole('radio', { name: '환경 변수' }))
    fireEvent.click(screen.getByRole('switch', { name: '민감 값' }))
    fireEvent.click(screen.getByRole('button', { name: '추가' }))
    await waitFor(() => {
      expect(mockCreateVariable).toHaveBeenCalledWith({
        key: 'TAGS', value: '', category: 'env', variable_type: 'hcl', sensitive: true,
      })
    })
  })

  it('marks HCL variables from the server type', () => {
    hookReturn = makeHook({ variables: [{ ...terraformVar, variable_type: 'hcl' }] })
    render(<VariableList workspaceId={WORKSPACE_ID} />)
    expect(screen.getByText('HCL')).toBeDefined()
  })
})

describe('VariableList - 상속된 값', () => {
  it('lists project variables and marks the ones a workspace value hides', async () => {
    hookReturn = makeHook({ variables: [terraformVar] })
    mockListProjectVariables.mockResolvedValue({
      data: {
        total: 2,
        items: [
          { id: 'p-1', key: 'TF_VAR_region', value: 'us-east-1', category: 'terraform', sensitive: false, hcl: false },
          { id: 'p-2', key: 'TF_LOG', value: 'WARN', category: 'env', sensitive: false, hcl: false },
        ],
      },
    })
    render(
      <MemoryRouter>
        <VariableList workspaceId={WORKSPACE_ID} projectId="prj-1" />
      </MemoryRouter>,
    )
    const section = await screen.findByRole('region', { name: /상속된 값/ })
    const rows = within(section).getAllByRole('row').slice(1)
    expect(rows[0].textContent).toContain('워크스페이스 값에 가려짐')
    expect(rows[1].textContent).toContain('적용됨')
    expect(within(section).getAllByRole('link', { name: '프로젝트 변수' })[0].getAttribute('href')).toBe('/projects/prj-1?tab=variables')

    const own = screen.getByRole('region', { name: /이 워크스페이스/ })
    expect(own.textContent).toContain('프로젝트 값을 덮어씀')
    expect(screen.getByText('프로젝트 · 2')).toBeDefined()
  })

  it('hides inherited values it cannot read', async () => {
    mockListProjectVariables.mockRejectedValue(new Error('403'))
    render(
      <MemoryRouter>
        <VariableList workspaceId={WORKSPACE_ID} projectId="prj-1" />
      </MemoryRouter>,
    )
    await waitFor(() => expect(mockListProjectVariables).toHaveBeenCalled())
    expect(screen.queryByRole('region', { name: /상속된 값/ })).toBeNull()
  })
})
