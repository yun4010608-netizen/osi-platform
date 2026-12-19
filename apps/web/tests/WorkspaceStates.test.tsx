/**
 * Unit tests for WorkspaceStates component
 * Requirements: 4.6, 4.7, 4.8, 4.10
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'

/* ── mock useStateVersions hook ────────────────────────── */

const mockFetchVersions = vi.fn()
const mockFetchVersionContent = vi.fn()
const mockDownloadState = vi.fn()
const mockRetry = vi.fn()

const defaultHookReturn = {
  versions: [] as unknown[],
  selectedVersion: null as unknown,
  loading: false,
  error: null as string | null,
  fetchVersions: mockFetchVersions,
  fetchVersionContent: mockFetchVersionContent,
  downloadState: mockDownloadState,
  retry: mockRetry,
}

let hookReturn = { ...defaultHookReturn }

vi.mock('@/hooks/useStateVersions', () => ({
  useStateVersions: () => hookReturn,
}))

/* Also mock workspace-api to prevent real imports in handleToggleCompare */
vi.mock('@/services/workspace-api', () => ({
  workspaceApi: {
    getStateVersion: vi.fn().mockResolvedValue({ data: { state: {} } }),
  },
}))

const mockListResources = vi.fn()
vi.mock('@/services/state-api', () => ({
  stateApi: { listResources: (...a: unknown[]) => mockListResources(...a) },
}))

import { WorkspaceStates } from '../src/components/workspace/WorkspaceStates'

/* ── helpers ────────────────────────────────────────────── */

function renderStates() {
  return render(
    <MemoryRouter>
      <WorkspaceStates workspaceId="ws-1" />
    </MemoryRouter>,
  )
}

const fakeVersions = [
  {
    id: 'sv-3',
    version_number: 3,
    serial: 10,
    run_id: 'run-abc12345',
    created_at: '2024-03-01T00:00:00Z',
    workspace_id: 'ws-1',
  },
  {
    id: 'sv-2',
    version_number: 2,
    serial: 9,
    run_id: 'run-def67890',
    created_at: '2024-02-01T00:00:00Z',
    workspace_id: 'ws-1',
  },
]

const fakeSelectedVersion = {
  ...fakeVersions[0],
  state: { resources: [{ type: 'aws_instance', name: 'web' }] },
}

/* ── setup ──────────────────────────────────────────────── */

beforeEach(() => {
  vi.clearAllMocks()
  hookReturn = { ...defaultHookReturn }
  // 서버 ResourceListResponse 모양 (관리 리소스만, attributes 포함)
  mockListResources.mockResolvedValue({ data: { workspace_id: 'ws-1', resource_count: 1, total: 1, resources: [{ address: 'aws_instance.web', type: 'aws_instance', name: 'web', provider: 'provider["registry.opentofu.org/hashicorp/aws"]', attributes: { id: 'i-1' } }] } })
})

/* ── tests ──────────────────────────────────────────────── */

describe('WorkspaceStates - empty state (Req 4.6)', () => {
  it('renders empty message when no versions exist', () => {
    hookReturn = { ...defaultHookReturn, versions: [], loading: false }
    renderStates()
    expect(screen.getByText('이 워크스페이스에 저장된 State가 없습니다.')).toBeDefined()
  })

  it('calls fetchVersions on mount', () => {
    hookReturn = { ...defaultHookReturn, versions: [], loading: false }
    renderStates()
    expect(mockFetchVersions).toHaveBeenCalledWith('ws-1')
  })
})

describe('WorkspaceStates - loading state (Req 4.8)', () => {
  it('renders skeleton UI during initial load', () => {
    hookReturn = { ...defaultHookReturn, loading: true, versions: [] }
    renderStates()
    expect(screen.getByTestId('workspace-states-skeleton')).toBeDefined()
  })
})

describe('WorkspaceStates - error state (Req 4.7)', () => {
  it('renders error message on API failure', () => {
    hookReturn = { ...defaultHookReturn, error: '서버 오류', versions: [] }
    renderStates()
    expect(screen.getByText('서버 오류')).toBeDefined()
  })

  it('renders retry button on error', () => {
    hookReturn = { ...defaultHookReturn, error: '서버 오류', versions: [] }
    renderStates()
    const retryButton = screen.getByRole('button', { name: /재시도/ })
    expect(retryButton).toBeDefined()
  })

  it('calls retry when retry button is clicked', async () => {
    hookReturn = { ...defaultHookReturn, error: '서버 오류', versions: [] }
    renderStates()
    const retryButton = screen.getByRole('button', { name: /재시도/ })
    retryButton.click()
    expect(mockRetry).toHaveBeenCalled()
  })
})

describe('WorkspaceStates - version selection (Req 4.10)', () => {
  it('auto-selects latest version and fetches its content', () => {
    hookReturn = {
      ...defaultHookReturn,
      versions: fakeVersions,
      selectedVersion: null,
    }
    renderStates()
    // The component auto-selects versions[0] (latest) and calls fetchVersionContent
    expect(mockFetchVersionContent).toHaveBeenCalledWith('ws-1', 'sv-3')
  })

  it('renders StateJsonViewer when a version is selected', () => {
    hookReturn = {
      ...defaultHookReturn,
      versions: fakeVersions,
      selectedVersion: fakeSelectedVersion,
    }
    renderStates()
    // The JSON viewer should render the state content tree
    expect(screen.getByTestId('state-json-tree')).toBeDefined()
  })
})

describe('WorkspaceStates - 보기 탭', () => {
  function renderWithVersion() {
    hookReturn = { ...defaultHookReturn, versions: fakeVersions, selectedVersion: fakeSelectedVersion }
    return renderStates()
  }

  it('keeps Diff disabled until a version to compare is picked', () => {
    renderWithVersion()
    const tabs = screen.getByRole('tablist', { name: 'State 보기' })
    expect((within(tabs).getByRole('tab', { name: 'Diff' }) as HTMLButtonElement).disabled).toBe(true)
    expect(within(tabs).getByRole('tab', { name: 'JSON' }).getAttribute('aria-selected')).toBe('true')
  })

  it('switches to Diff once a second version is checked', async () => {
    renderWithVersion()
    fireEvent.click(screen.getByLabelText('v2 비교 선택'))
    await waitFor(() => expect(screen.getByTestId('state-diff-viewer')).toBeDefined())
    expect(screen.getByRole('tab', { name: 'Diff' }).getAttribute('aria-selected')).toBe('true')
    // 오래된 버전(A · serial 9)이 왼쪽
    expect(screen.getByTestId('state-diff-viewer').textContent).toMatch(/A · serial 9.*B · serial 10/)
  })

  it('lists current resources in the resource tab', async () => {
    renderWithVersion()
    const tab = await screen.findByRole('tab', { name: '리소스 1' })
    fireEvent.click(tab)
    expect(screen.getByText('aws_instance.web')).toBeDefined()
  })

  it('downloads the version being viewed', () => {
    renderWithVersion()
    fireEvent.click(screen.getByRole('button', { name: 'serial 10 다운로드' }))
    expect(mockDownloadState).toHaveBeenCalledWith('ws-1', 'sv-3')
  })

  it('shows an empty state when the state file is missing (404)', () => {
    hookReturn = { ...defaultHookReturn, versions: fakeVersions, selectedVersion: null, missing: true } as typeof hookReturn
    renderStates()
    expect(screen.getByText(/이 버전의 State 파일이 아직 없습니다/)).toBeDefined()
    expect(screen.queryByRole('alert')).toBeNull()
  })
})
