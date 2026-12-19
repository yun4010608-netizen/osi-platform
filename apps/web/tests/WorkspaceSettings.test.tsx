/**
 * Unit tests for WorkspaceSettings
 * Requirements: 10.1–10.4 (설정 탭 VCS Provider 연동 표시)
 *
 * 1. vcs_provider_id 있는 경우: VCS Provider 이름과 연결된 저장소 정보 표시
 * 2. vcs_provider_id 있는 경우: "저장소 변경" 버튼 표시
 * 3. vcs_provider_id 없는 경우: 수동 URL 입력 필드 표시
 * 4. 저장소 변경 다이얼로그 열기 및 저장소 목록 표시
 * 5. 저장소 선택 시 URL/branch 필드 업데이트
 * 6. 저장 시 업데이트된 vcs_repo_url, branch 포함
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import type { Workspace, VCSProvider, GitHubRepo } from '@/types'

// Radix UI Switch uses ResizeObserver which is not available in jsdom
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown

/* ── mocks ─────────────────────────────────────────────── */

const mockNavigate = vi.fn()

vi.mock('react-router-dom', () => ({
  useNavigate: () => mockNavigate,
}))

vi.mock('@/contexts/OsiAuthContext', () => ({
  useOsiAuth: () => ({
    hasPermission: (p: string) => p === 'workspace:update' || p === 'workspace:delete',
  }),
}))

const mockProviders: VCSProvider[] = [
  {
    id: 'prov-1',
    name: 'My GitHub App',
    provider_type: 'github_app',
    app_id: 12345,
    app_name: 'org-github-app',
    installation_id: 42,
    created_at: '2024-06-01T00:00:00Z',
    updated_at: null,
    created_by: 'admin',
  },
]

let providersHookReturn = {
  providers: mockProviders,
  loading: false,
}

vi.mock('@/hooks/useVCSProviders', () => ({
  useVCSProviders: () => providersHookReturn,
}))

const mockGetVCSProviderRepos = vi.fn()

vi.mock('@/services/admin-api', () => ({
  adminApi: {
    getVCSProviderRepos: (...args: unknown[]) => mockGetVCSProviderRepos(...args),
  },
}))

const mockWorkspaceUpdate = vi.fn()
const mockWorkspaceDelete = vi.fn()

vi.mock('@/services/workspace-api', () => ({
  workspaceApi: {
    update: (...args: unknown[]) => mockWorkspaceUpdate(...args),
    delete: (...args: unknown[]) => mockWorkspaceDelete(...args),
  },
}))

const mockLockStatus = vi.fn()
const mockForceUnlock = vi.fn()
vi.mock('@/services/lock-api', () => ({
  lockApi: {
    getStatus: (...args: unknown[]) => mockLockStatus(...args),
    forceUnlock: (...args: unknown[]) => mockForceUnlock(...args),
  },
}))

import { WorkspaceSettings } from '../src/components/workspace/WorkspaceSettings'

/* ── fixtures ──────────────────────────────────────────── */

const baseWorkspace: Workspace = {
  id: 'ws-1',
  name: 'test-workspace',
  description: 'A test workspace',
  vcs_repo_url: 'https://github.com/org/repo',
  vcs_branch: 'main',
  working_directory: '/',
  opentofu_version: '1.11.5',
  auto_apply: false,
  tags: [],
  last_run: null,
  created_at: '2024-01-01T00:00:00Z',
  updated_at: '2024-01-02T00:00:00Z',
}

const workspaceWithProvider: Workspace = {
  ...baseWorkspace,
  vcs_provider_id: 'prov-1',
}

const workspaceWithoutProvider: Workspace = {
  ...baseWorkspace,
  vcs_provider_id: undefined,
}

const mockRepos: GitHubRepo[] = [
  {
    id: 1,
    full_name: 'org/infra-repo',
    html_url: 'https://github.com/org/infra-repo',
    default_branch: 'main',
    private: false,
    description: 'Infrastructure repo',
  },
  {
    id: 2,
    full_name: 'org/app-repo',
    html_url: 'https://github.com/org/app-repo',
    default_branch: 'develop',
    private: true,
    description: null,
  },
]

/* ── setup ──────────────────────────────────────────────── */

beforeEach(() => {
  vi.clearAllMocks()
  providersHookReturn = { providers: mockProviders, loading: false }
  mockGetVCSProviderRepos.mockResolvedValue({ data: mockRepos })
  mockWorkspaceUpdate.mockResolvedValue({ data: workspaceWithProvider })
  mockLockStatus.mockResolvedValue({ data: { locked: false, message: '' } })
})

/* ── tests ──────────────────────────────────────────────── */

describe('WorkspaceSettings - VCS Provider 연동 표시 (Req 10.1)', () => {
  it('shows VCS Provider name and linked repo info when workspace has vcs_provider_id', () => {
    render(<WorkspaceSettings workspace={workspaceWithProvider} />)

    // VCS Provider name resolved from providers list
    expect(screen.getByText('My GitHub App')).toBeDefined()

    // Linked repo URL shown in read-only input
    const repoInput = screen.getByDisplayValue('https://github.com/org/repo')
    expect(repoInput).toBeDefined()
    expect(repoInput.getAttribute('readonly')).not.toBeNull()
  })

  it('shows "저장소 변경" button when workspace has vcs_provider_id', () => {
    render(<WorkspaceSettings workspace={workspaceWithProvider} />)

    expect(screen.getByRole('button', { name: /저장소 변경/ })).toBeDefined()
  })
})

describe('WorkspaceSettings - 수동 URL 입력 (Req 10.3)', () => {
  it('shows editable VCS repo URL input when workspace has no vcs_provider_id', () => {
    render(<WorkspaceSettings workspace={workspaceWithoutProvider} />)

    // Manual URL input field (editable, not read-only)
    const urlInput = screen.getByLabelText('VCS 저장소 URL')
    expect(urlInput).toBeDefined()
    expect(urlInput.getAttribute('readonly')).toBeNull()

    // No "저장소 변경" button
    expect(screen.queryByRole('button', { name: /저장소 변경/ })).toBeNull()
  })
})

describe('WorkspaceSettings - 저장소 변경 다이얼로그 (Req 10.2)', () => {
  it('opens repo selection dialog and shows repo list', async () => {
    render(<WorkspaceSettings workspace={workspaceWithProvider} />)

    // Click "저장소 변경"
    fireEvent.click(screen.getByRole('button', { name: /저장소 변경/ }))

    // Dialog should open — title appears both as button text and dialog heading
    await waitFor(() => {
      expect(screen.getAllByText('저장소 변경').length).toBeGreaterThanOrEqual(2)
    })

    // Wait for repos to load
    await waitFor(() => {
      expect(screen.getByText('org/infra-repo')).toBeDefined()
      expect(screen.getByText('org/app-repo')).toBeDefined()
    })

    // Verify API was called with the provider ID
    expect(mockGetVCSProviderRepos).toHaveBeenCalledWith('prov-1', undefined)
  })
})

describe('WorkspaceSettings - 저장소 선택 (Req 10.2)', () => {
  it('updates URL and branch fields when a repo is selected in the dialog', async () => {
    render(<WorkspaceSettings workspace={workspaceWithProvider} />)

    // Open dialog
    fireEvent.click(screen.getByRole('button', { name: /저장소 변경/ }))

    // Wait for repos
    await waitFor(() => {
      expect(screen.getByText('org/app-repo')).toBeDefined()
    })

    // Select the second repo
    fireEvent.click(screen.getByText('org/app-repo'))

    // Dialog should close and fields should be updated
    await waitFor(() => {
      expect(screen.getByDisplayValue('https://github.com/org/app-repo')).toBeDefined()
      expect(screen.getByDisplayValue('develop')).toBeDefined()
    })
  })
})

describe('WorkspaceSettings - 저장 시 업데이트 (Req 10.4)', () => {
  it('includes updated vcs_repo_url and branch in save request', async () => {
    render(<WorkspaceSettings workspace={workspaceWithProvider} />)

    // Open dialog and select a different repo
    fireEvent.click(screen.getByRole('button', { name: /저장소 변경/ }))

    await waitFor(() => {
      expect(screen.getByText('org/app-repo')).toBeDefined()
    })

    fireEvent.click(screen.getByText('org/app-repo'))

    // Wait for dialog to close and fields to update
    await waitFor(() => {
      expect(screen.getByDisplayValue('https://github.com/org/app-repo')).toBeDefined()
    })

    // Submit the form
    const saveBtn = screen.getByRole('button', { name: '변경 사항 저장' })
    fireEvent.click(saveBtn)

    await waitFor(() => {
      expect(mockWorkspaceUpdate).toHaveBeenCalledWith('ws-1', expect.objectContaining({
        vcs_repo_url: 'https://github.com/org/app-repo',
        vcs_branch: 'develop',
      }))
    })
  })
})

describe('WorkspaceSettings - 섹션 · 잠금 · 위험 영역', () => {
  it('lists the sections in a side nav', () => {
    render(<WorkspaceSettings workspace={workspaceWithoutProvider} />)
    const nav = screen.getByRole('navigation', { name: '설정 섹션' })
    expect(Array.from(nav.querySelectorAll('a')).map((a) => a.textContent)).toEqual(['일반', 'VCS · 트리거', '승인', '잠금', '위험 영역'])
  })

  it('explains that triggers need a VCS provider', () => {
    render(<WorkspaceSettings workspace={workspaceWithoutProvider} />)
    expect(screen.getByText(/VCS Provider 와 연결된 워크스페이스만/)).toBeDefined()
  })

  it('shows who holds the lock and force-unlocks it', async () => {
    mockLockStatus.mockResolvedValueOnce({
      data: { locked: true, message: '', lock_info: { workspace_id: 'ws-1', locked_by: 'runner', locked_at: '2024-01-01T00:00:00Z', expires_at: '', run_id: 'run-8f3a21', operation: 'apply' } },
    })
    mockForceUnlock.mockResolvedValue({ data: { locked: false, message: '' } })
    render(<WorkspaceSettings workspace={workspaceWithoutProvider} />)
    await waitFor(() => expect(screen.getByText('run-8f3a21')).toBeDefined())
    fireEvent.click(screen.getByRole('button', { name: '강제 해제' }))
    // 잠금을 가진 Run 이 살아 있을 수 있어 워크스페이스 이름을 입력해야 푼다
    const dialog = await screen.findByRole('dialog')
    const confirm = within(dialog).getByRole('button', { name: '강제 해제' })
    expect(confirm).toHaveProperty('disabled', true)
    fireEvent.change(within(dialog).getByLabelText(/입력하세요/), { target: { value: 'test-workspace' } })
    fireEvent.click(confirm)
    await waitFor(() => expect(mockForceUnlock).toHaveBeenCalledWith('ws-1'))
    await waitFor(() => expect(screen.getByText('지금은 잠금이 없습니다.')).toBeDefined())
  })

  it('deletes only after the name is typed', async () => {
    mockWorkspaceDelete.mockResolvedValue({})
    render(<WorkspaceSettings workspace={workspaceWithoutProvider} />)
    fireEvent.click(screen.getByRole('button', { name: '워크스페이스 삭제' }))
    const confirm = await screen.findByRole('button', { name: '삭제' })
    expect((confirm as HTMLButtonElement).disabled).toBe(true)
    fireEvent.change(screen.getByLabelText('워크스페이스 이름'), { target: { value: 'test-workspace' } })
    expect((confirm as HTMLButtonElement).disabled).toBe(false)
    fireEvent.click(confirm)
    await waitFor(() => expect(mockWorkspaceDelete).toHaveBeenCalledWith('ws-1'))
    await waitFor(() => expect(mockNavigate).toHaveBeenCalledWith('/'))
  })
})
