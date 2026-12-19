/**
 * Unit tests for WizardStepConnectVCS
 * Requirements: 3.1–3.7 (마법사 VCS 연결 단계)
 *
 * 1. Provider 카드 표시 (name, app_name, installation 상태 배지)
 * 2. Provider 카드 클릭 시 onChange 호출
 * 3. 선택된 Provider 카드 시각적 강조
 * 4. 로딩 상태 Skeleton 표시
 * 5. 에러 상태 메시지 및 재시도 버튼
 * 6. 빈 목록 안내 메시지
 * 7. installation_id 없는 Provider 선택 시 경고 메시지
 */
import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { WizardStepConnectVCS } from '../src/components/workspace/wizard/WizardStepConnectVCS'
import type { VCSProvider } from '@/types'

/* ── helpers ────────────────────────────────────────────── */

const installedProvider: VCSProvider = {
  id: 'prov-1',
  name: 'My GitHub App',
  provider_type: 'github_app',
  app_id: 12345,
  app_name: 'org-github-app',
  installation_id: 42,
  created_at: '2024-06-01T00:00:00Z',
  updated_at: null,
  created_by: 'admin',
}

const uninstalledProvider: VCSProvider = {
  id: 'prov-2',
  name: 'Uninstalled App',
  provider_type: 'github_app',
  app_id: 67890,
  app_name: 'other-app',
  installation_id: null,
  created_at: '2024-06-02T00:00:00Z',
  updated_at: null,
  created_by: 'admin',
}

const defaultProps = {
  value: null as string | null,
  onChange: vi.fn(),
  providers: [installedProvider, uninstalledProvider],
  loading: false,
  error: null as string | null,
  onRetry: vi.fn(),
}

/* ── tests ──────────────────────────────────────────────── */

describe('WizardStepConnectVCS - Provider 카드 표시 (Req 3.2)', () => {
  it('renders provider cards with name, app_name, and installation badge', () => {
    render(<WizardStepConnectVCS {...defaultProps} />)

    // Provider names
    expect(screen.getByText('My GitHub App')).toBeDefined()
    expect(screen.getByText('Uninstalled App')).toBeDefined()

    // App names
    expect(screen.getByText('org-github-app')).toBeDefined()
    expect(screen.getByText('other-app')).toBeDefined()

    // Installation badges
    expect(screen.getByText('설치됨')).toBeDefined()
    expect(screen.getByText('미설치')).toBeDefined()
  })
})

describe('WizardStepConnectVCS - Provider 선택 (Req 3.3)', () => {
  it('calls onChange with provider ID when a card is clicked', () => {
    const onChange = vi.fn()
    render(<WizardStepConnectVCS {...defaultProps} onChange={onChange} />)

    fireEvent.click(screen.getByText('My GitHub App'))
    expect(onChange).toHaveBeenCalledWith('prov-1')

    fireEvent.click(screen.getByText('Uninstalled App'))
    expect(onChange).toHaveBeenCalledWith('prov-2')
  })

  it('visually highlights the selected provider card', () => {
    const { container } = render(
      <WizardStepConnectVCS {...defaultProps} value="prov-1" />,
    )

    const buttons = container.querySelectorAll('button')
    const selectedBtn = Array.from(buttons).find(btn =>
      btn.textContent?.includes('My GitHub App'),
    )
    const unselectedBtn = Array.from(buttons).find(btn =>
      btn.textContent?.includes('Uninstalled App'),
    )

    expect(selectedBtn?.className).toContain('border-primary')
    expect(unselectedBtn?.className).not.toContain('border-primary')
  })
})

describe('WizardStepConnectVCS - 로딩 상태 (Req 3.4)', () => {
  it('shows skeleton placeholders when loading', () => {
    const { container } = render(
      <WizardStepConnectVCS {...defaultProps} loading={true} providers={[]} />,
    )

    // Skeleton elements should be rendered (ProviderCardSkeleton renders multiple Skeleton components)
    const skeletons = container.querySelectorAll('[class*="animate-pulse"], [data-slot="skeleton"]')
    expect(skeletons.length).toBeGreaterThan(0)
  })

  it('does not show provider cards when loading', () => {
    render(
      <WizardStepConnectVCS {...defaultProps} loading={true} providers={[]} />,
    )

    expect(screen.queryByText('My GitHub App')).toBeNull()
  })
})

describe('WizardStepConnectVCS - 에러 상태 (Req 3.5)', () => {
  it('shows error message and retry button on error', () => {
    const onRetry = vi.fn()
    render(
      <WizardStepConnectVCS
        {...defaultProps}
        error="VCS Provider 목록을 불러올 수 없습니다"
        providers={[]}
        onRetry={onRetry}
      />,
    )

    expect(
      screen.getByText('VCS Provider 목록을 불러올 수 없습니다'),
    ).toBeDefined()

    const retryBtn = screen.getByRole('button', { name: /다시 시도/ })
    expect(retryBtn).toBeDefined()

    fireEvent.click(retryBtn)
    expect(onRetry).toHaveBeenCalledOnce()
  })
})

describe('WizardStepConnectVCS - 빈 목록 (Req 3.6)', () => {
  it('shows empty state guidance message when no providers exist', () => {
    render(
      <WizardStepConnectVCS {...defaultProps} providers={[]} />,
    )

    expect(
      screen.getByText('등록된 VCS Provider가 없습니다'),
    ).toBeDefined()
    expect(
      screen.getByText('관리자에게 VCS Provider 등록을 요청하세요.'),
    ).toBeDefined()
  })
})

describe('WizardStepConnectVCS - installation 미설정 경고 (Req 3.7)', () => {
  it('shows warning when selecting a provider without installation_id', () => {
    render(
      <WizardStepConnectVCS {...defaultProps} value="prov-2" />,
    )

    expect(
      screen.getByText(/GitHub App이 설치되지 않아 저장소 목록을 조회할 수 없습니다/),
    ).toBeDefined()
  })

  it('does not show warning when selecting an installed provider', () => {
    render(
      <WizardStepConnectVCS {...defaultProps} value="prov-1" />,
    )

    expect(
      screen.queryByText(/GitHub App이 설치되지 않아/),
    ).toBeNull()
  })
})
