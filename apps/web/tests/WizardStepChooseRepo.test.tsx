/**
 * Unit tests for WizardStepChooseRepo
 * Requirements: 4.1–4.8 (마법사 저장소 선택 단계)
 *
 * 1. 저장소 목록 표시 (full_name, description, default_branch, private/public 배지)
 * 2. 저장소 클릭 시 onChange 호출 (html_url, default_branch)
 * 3. 검색 입력 시 API 호출 (debounce)
 * 4. 직접 입력 토글 시 URL/branch 입력 필드 전환
 * 5. 로딩 상태 Skeleton 표시
 * 6. 에러 상태 메시지 및 재시도 버튼
 * 7. 빈 목록 안내 메시지
 * 8. Provider 미선택 시 안내 메시지
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor, act } from '@testing-library/react'
import { WizardStepChooseRepo } from '../src/components/workspace/wizard/WizardStepChooseRepo'
import type { GitHubRepo } from '@/types'

/* ── mocks ─────────────────────────────────────────────── */

const mockGetVCSProviderRepos = vi.fn()

vi.mock('@/services/admin-api', () => ({
  adminApi: {
    getVCSProviderRepos: (...args: unknown[]) => mockGetVCSProviderRepos(...args),
  },
}))

/* ── fixtures ──────────────────────────────────────────── */

const repoPublic: GitHubRepo = {
  id: 1,
  full_name: 'org/infra-repo',
  html_url: 'https://github.com/org/infra-repo',
  default_branch: 'main',
  private: false,
  description: 'Infrastructure repository',
}

const repoPrivate: GitHubRepo = {
  id: 2,
  full_name: 'org/secret-repo',
  html_url: 'https://github.com/org/secret-repo',
  default_branch: 'develop',
  private: true,
  description: null,
}

const defaultProps = {
  providerId: 'prov-1',
  value: '',
  branch: '',
  onChange: vi.fn(),
}

/* ── helpers ────────────────────────────────────────────── */

beforeEach(() => {
  vi.clearAllMocks()
})

/* ── tests ──────────────────────────────────────────────── */

describe('WizardStepChooseRepo - 저장소 목록 표시 (Req 4.2)', () => {
  it('renders repos with full_name, description, default_branch, and private/public badge', async () => {
    mockGetVCSProviderRepos.mockResolvedValue({ data: [repoPublic, repoPrivate] })

    render(<WizardStepChooseRepo {...defaultProps} />)

    await waitFor(() => {
      expect(screen.getByText('org/infra-repo')).toBeDefined()
    })

    // full_name
    expect(screen.getByText('org/infra-repo')).toBeDefined()
    expect(screen.getByText('org/secret-repo')).toBeDefined()

    // description (only repoPublic has one)
    expect(screen.getByText('Infrastructure repository')).toBeDefined()

    // default_branch
    expect(screen.getByText('main')).toBeDefined()
    expect(screen.getByText('develop')).toBeDefined()

    // private/public badges
    expect(screen.getByText('Public')).toBeDefined()
    expect(screen.getByText('Private')).toBeDefined()
  })
})

describe('WizardStepChooseRepo - 저장소 선택 (Req 4.3)', () => {
  it('calls onChange with html_url and default_branch when a repo is clicked', async () => {
    mockGetVCSProviderRepos.mockResolvedValue({ data: [repoPublic, repoPrivate] })
    const onChange = vi.fn()

    render(<WizardStepChooseRepo {...defaultProps} onChange={onChange} />)

    await waitFor(() => {
      expect(screen.getByText('org/infra-repo')).toBeDefined()
    })

    fireEvent.click(screen.getByText('org/infra-repo'))
    expect(onChange).toHaveBeenCalledWith(
      'https://github.com/org/infra-repo',
      'main',
    )

    fireEvent.click(screen.getByText('org/secret-repo'))
    expect(onChange).toHaveBeenCalledWith(
      'https://github.com/org/secret-repo',
      'develop',
    )
  })

  it('highlights the selected repo', async () => {
    mockGetVCSProviderRepos.mockResolvedValue({ data: [repoPublic, repoPrivate] })

    const { container } = render(
      <WizardStepChooseRepo
        {...defaultProps}
        value="https://github.com/org/infra-repo"
      />,
    )

    await waitFor(() => {
      expect(screen.getByText('org/infra-repo')).toBeDefined()
    })

    const buttons = container.querySelectorAll('button')
    const selectedBtn = Array.from(buttons).find(btn =>
      btn.textContent?.includes('org/infra-repo'),
    )
    const unselectedBtn = Array.from(buttons).find(btn =>
      btn.textContent?.includes('org/secret-repo'),
    )

    expect(selectedBtn?.className).toContain('border-primary')
    expect(unselectedBtn?.className).not.toContain('border-primary')
  })
})

describe('WizardStepChooseRepo - 검색 (Req 4.4)', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('calls API with search term after debounce', async () => {
    vi.useFakeTimers()
    mockGetVCSProviderRepos.mockResolvedValue({ data: [repoPublic, repoPrivate] })

    render(<WizardStepChooseRepo {...defaultProps} />)

    // Initial fetch fires immediately (useEffect)
    await act(async () => {
      await vi.runAllTimersAsync()
    })
    expect(mockGetVCSProviderRepos).toHaveBeenCalledWith('prov-1', undefined)

    mockGetVCSProviderRepos.mockClear()
    mockGetVCSProviderRepos.mockResolvedValue({ data: [repoPublic] })

    const searchInput = screen.getByPlaceholderText('저장소 검색...')
    fireEvent.change(searchInput, { target: { value: 'infra' } })

    // Before debounce: no new call
    expect(mockGetVCSProviderRepos).not.toHaveBeenCalled()

    // After debounce (300ms)
    await act(async () => {
      await vi.advanceTimersByTimeAsync(300)
    })

    expect(mockGetVCSProviderRepos).toHaveBeenCalledWith('prov-1', 'infra')
  })
})

describe('WizardStepChooseRepo - 직접 입력 토글 (Req 4.8)', () => {
  it('switches to manual URL/branch input fields when toggled', async () => {
    mockGetVCSProviderRepos.mockResolvedValue({ data: [repoPublic] })

    render(<WizardStepChooseRepo {...defaultProps} />)

    await waitFor(() => {
      expect(screen.getByText('org/infra-repo')).toBeDefined()
    })

    // Toggle to manual mode
    const toggle = screen.getByRole('switch')
    fireEvent.click(toggle)

    // Manual input fields should appear
    expect(screen.getByLabelText('저장소 URL')).toBeDefined()
    expect(screen.getByLabelText('브랜치')).toBeDefined()

    // Repo list should be gone
    expect(screen.queryByText('org/infra-repo')).toBeNull()
  })

  it('calls onChange when manual URL/branch inputs change', async () => {
    mockGetVCSProviderRepos.mockResolvedValue({ data: [] })
    const onChange = vi.fn()

    render(
      <WizardStepChooseRepo
        {...defaultProps}
        onChange={onChange}
        value="https://github.com/org/my-repo"
        branch="main"
      />,
    )

    // Wait for initial fetch to complete
    await waitFor(() => {
      expect(mockGetVCSProviderRepos).toHaveBeenCalled()
    })

    // Toggle to manual mode
    const toggle = screen.getByRole('switch')
    fireEvent.click(toggle)

    const urlInput = screen.getByLabelText('저장소 URL')
    fireEvent.change(urlInput, {
      target: { value: 'https://github.com/org/new-repo' },
    })
    expect(onChange).toHaveBeenCalledWith(
      'https://github.com/org/new-repo',
      'main',
    )

    const branchInput = screen.getByLabelText('브랜치')
    fireEvent.change(branchInput, { target: { value: 'feature' } })
    expect(onChange).toHaveBeenCalledWith(
      'https://github.com/org/my-repo',
      'feature',
    )
  })
})

describe('WizardStepChooseRepo - 로딩 상태 (Req 4.5)', () => {
  it('shows skeleton placeholders while loading', () => {
    // Never resolve so loading stays true
    mockGetVCSProviderRepos.mockReturnValue(new Promise(() => {}))

    const { container } = render(<WizardStepChooseRepo {...defaultProps} />)

    const skeletons = container.querySelectorAll(
      '[class*="animate-pulse"], [data-slot="skeleton"]',
    )
    expect(skeletons.length).toBeGreaterThan(0)
  })
})

describe('WizardStepChooseRepo - 에러 상태 (Req 4.6)', () => {
  it('shows error message and retry button on fetch failure', async () => {
    mockGetVCSProviderRepos.mockRejectedValue({
      response: { data: { detail: '저장소 목록을 불러올 수 없습니다.' } },
    })

    render(<WizardStepChooseRepo {...defaultProps} />)

    await waitFor(() => {
      expect(
        screen.getByText('저장소 목록을 불러올 수 없습니다.'),
      ).toBeDefined()
    })

    // Retry button
    const retryBtn = screen.getByRole('button', { name: /다시 시도/ })
    expect(retryBtn).toBeDefined()

    // Click retry triggers new fetch
    mockGetVCSProviderRepos.mockResolvedValue({ data: [repoPublic] })
    fireEvent.click(retryBtn)

    await waitFor(() => {
      expect(screen.getByText('org/infra-repo')).toBeDefined()
    })
  })
})

describe('WizardStepChooseRepo - 빈 목록 (Req 4.7)', () => {
  it('shows empty state message when no repos are returned', async () => {
    mockGetVCSProviderRepos.mockResolvedValue({ data: [] })

    render(<WizardStepChooseRepo {...defaultProps} />)

    await waitFor(() => {
      expect(
        screen.getByText('접근 가능한 저장소가 없습니다'),
      ).toBeDefined()
    })
  })
})

describe('WizardStepChooseRepo - Provider 미선택 (Req 4.1)', () => {
  it('shows guidance message when no provider is selected', () => {
    render(
      <WizardStepChooseRepo
        {...defaultProps}
        providerId={null}
      />,
    )

    expect(
      screen.getByText('VCS Provider를 먼저 선택하세요'),
    ).toBeDefined()
    expect(
      screen.getByText(
        '이전 단계에서 VCS Provider를 선택한 후 저장소를 선택할 수 있습니다.',
      ),
    ).toBeDefined()
  })

  it('does not call API when no provider is selected', () => {
    render(
      <WizardStepChooseRepo
        {...defaultProps}
        providerId={null}
      />,
    )

    expect(mockGetVCSProviderRepos).not.toHaveBeenCalled()
  })
})
