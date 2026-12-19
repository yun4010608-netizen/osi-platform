/**
 * TFC 가져오기: 단계 카드(지금 단계 · 끝난 단계의 고른 값) · TFC 쪽 안내
 */
import { describe, it, expect, vi } from 'vitest'
import { render, screen, within } from '@testing-library/react'

const wizardState = {
  step: 3,
  apiKey: 'k',
  organizations: ['owen-tfc'],
  selectedOrganization: 'owen-tfc',
  selectedProject: { id: 'prj-tfc', name: 'Infra-Prod' },
  workspaces: [],
  selectedWorkspaceIds: ['a', 'b'],
  targetProjectId: '',
  vcsProviderId: '',
  jobId: null,
}
vi.mock('@/hooks/useMigrationWizard', () => ({
  useMigrationWizard: () => ({
    ...wizardState,
    setStep: vi.fn(), setApiKey: vi.fn(), setOrganizations: vi.fn(), setSelectedOrganization: vi.fn(),
    setSelectedProject: vi.fn(), setWorkspaces: vi.fn(), toggleWorkspace: vi.fn(), toggleAllWorkspaces: vi.fn(),
    setTargetProjectId: vi.fn(), setVcsProviderId: vi.fn(), setJobId: vi.fn(),
  }),
}))
vi.mock('@/hooks/useVCSProviders', () => ({ useVCSProviders: () => ({ providers: [] }) }))
const auth = { role: 'administrator' }
vi.mock('@/contexts/OsiAuthContext', () => ({ useOsiAuth: () => ({ userRole: auth.role }) }))
vi.mock('@/components/migration/WorkspaceSelectStep', () => ({ WorkspaceSelectStep: () => <div data-testid="ws-step" /> }))
vi.mock('@/services/project-api', () => ({ projectApi: { list: vi.fn().mockResolvedValue({ data: { items: [] } }) } }))

import MigrationWizardPage from '../src/pages/MigrationWizardPage'

describe('MigrationWizardPage', () => {
  it('marks the current step and shows what was chosen before it', () => {
    render(<MigrationWizardPage />)
    const steps = screen.getByRole('list', { name: '마이그레이션 단계' })
    const items = within(steps).getAllByRole('listitem')
    expect(items).toHaveLength(5)
    expect(items[2].getAttribute('aria-current')).toBe('step')
    expect(items[0].textContent).toContain('owen-tfc')
    expect(items[1].textContent).toContain('Infra-Prod')
    expect(items[2].textContent).toContain('2개 선택')
    expect(screen.getByTestId('ws-step')).toBeDefined()
  })

  it('reminds that the Terraform Cloud side is left alone', () => {
    render(<MigrationWizardPage />)
    expect(screen.getByRole('heading', { level: 1, name: 'Terraform Cloud에서 가져오기' })).toBeDefined()
    expect(screen.getByText(/Terraform Cloud 쪽 워크스페이스는 건드리지 않습니다/)).toBeDefined()
  })

  it('tells non-admins that migration is admin-only (the server answers 403)', () => {
    auth.role = 'operator'
    render(<MigrationWizardPage />)
    expect(screen.getByText('마이그레이션은 관리자만 할 수 있습니다.')).toBeDefined()
    expect(screen.queryByRole('list', { name: '마이그레이션 단계' })).toBeNull()
    auth.role = 'administrator'
  })
})
