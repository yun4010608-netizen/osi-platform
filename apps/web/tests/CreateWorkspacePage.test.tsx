/**
 * 새 워크스페이스 마법사: 세로 단계 · 요약 · 변수 저장 · 변수 없이 만들기
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'

globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver

const mockNavigate = vi.fn()
vi.mock('react-router-dom', async (orig) => {
  const actual = await orig<typeof import('react-router-dom')>()
  return { ...actual, useNavigate: () => mockNavigate }
})

vi.mock('@/hooks/useVCSProviders', () => ({
  useVCSProviders: () => ({ providers: [], loading: false, error: null, refetch: vi.fn() }),
}))
vi.mock('@/hooks/useOrganization', () => ({
  useOrganization: () => ({ org: { id: 'org-1', name: 'owen-infra' } }),
}))
const mockToast = vi.fn()
vi.mock('@/hooks/use-toast', () => ({ useToast: () => ({ toast: mockToast }) }))

const mockCreate = vi.fn()
const mockCreateVariable = vi.fn()
vi.mock('@/services/workspace-api', () => ({
  workspaceApi: {
    create: (...a: unknown[]) => mockCreate(...a),
    createVariable: (...a: unknown[]) => mockCreateVariable(...a),
  },
}))

import CreateWorkspacePage from '../src/pages/CreateWorkspacePage'

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/projects/prj-1/workspaces/new']}>
      <Routes>
        <Route path="/projects/:projectId/workspaces/new" element={<CreateWorkspacePage />} />
      </Routes>
    </MemoryRouter>,
  )
}

function goToSettings() {
  fireEvent.click(screen.getByRole('button', { name: /CLI · API/ }))
  fireEvent.click(screen.getByRole('button', { name: /다음/ }))
  fireEvent.change(screen.getByLabelText(/이름/), { target: { value: 'prod-eks' } })
}

beforeEach(() => {
  vi.clearAllMocks()
  mockCreate.mockResolvedValue({ data: { id: 'ws-new' } })
  mockCreateVariable.mockResolvedValue({ data: {} })
})

describe('CreateWorkspacePage', () => {
  it('shows steps vertically with the current one marked', () => {
    renderPage()
    const steps = screen.getByRole('navigation', { name: '만들기 단계' })
    const items = within(steps).getAllByRole('listitem')
    expect(items[0].getAttribute('aria-current')).toBe('step')
    expect(screen.getByText('1단계 / 5')).toBeDefined()
  })

  it('summarises the settings while typing', () => {
    renderPage()
    goToSettings()
    const summary = screen.getByRole('complementary', { name: '설정 요약' })
    expect(summary.textContent).toContain('prod-eks')
    expect(summary.textContent).toContain('CLI 기반 · VCS 없음')
    expect(summary.textContent).toContain('항상 승인')
    // CLI 흐름은 3단계
    expect(screen.getByText('2단계 / 3')).toBeDefined()
  })

  it('creates without variables from the settings step', async () => {
    renderPage()
    goToSettings()
    fireEvent.click(screen.getByRole('button', { name: '변수 없이 만들기' }))
    await waitFor(() => expect(mockCreate).toHaveBeenCalled())
    expect(mockCreate.mock.calls[0][0]).toMatchObject({ name: 'prod-eks', project_id: 'prj-1', organization_id: 'org-1' })
    expect(mockCreateVariable).not.toHaveBeenCalled()
    await waitFor(() => expect(mockNavigate).toHaveBeenCalledWith('/workspaces/ws-new'))
  })

  it('saves the variables entered in the wizard', async () => {
    renderPage()
    goToSettings()
    fireEvent.click(screen.getByRole('button', { name: /다음: 변수/ }))
    fireEvent.change(screen.getByLabelText('키'), { target: { value: 'region' } })
    fireEvent.change(screen.getByLabelText('값'), { target: { value: 'ap-northeast-2' } })
    fireEvent.click(screen.getByRole('button', { name: /^추가$/ }))
    fireEvent.click(screen.getByRole('button', { name: '워크스페이스 생성' }))
    await waitFor(() =>
      expect(mockCreateVariable).toHaveBeenCalledWith('ws-new', { key: 'region', value: 'ap-northeast-2', category: 'terraform', sensitive: false }),
    )
    await waitFor(() => expect(mockNavigate).toHaveBeenCalledWith('/workspaces/ws-new'))
  })

  it('lands on the variables tab when a variable could not be created', async () => {
    mockCreateVariable.mockRejectedValue(new Error('500'))
    renderPage()
    goToSettings()
    fireEvent.click(screen.getByRole('button', { name: /다음: 변수/ }))
    fireEvent.change(screen.getByLabelText('키'), { target: { value: 'region' } })
    fireEvent.click(screen.getByRole('button', { name: /^추가$/ }))
    fireEvent.click(screen.getByRole('button', { name: '워크스페이스 생성' }))
    await waitFor(() => expect(mockNavigate).toHaveBeenCalledWith('/workspaces/ws-new?tab=variables'))
    expect(mockToast).toHaveBeenCalledWith(expect.objectContaining({ title: '변수 1개를 만들지 못했습니다' }))
  })
})
