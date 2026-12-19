/**
 * VCS 트리거 설정 UI 단위 테스트
 * Requirements: 9.1, 9.2, 9.3, 9.4, 9.5, 9.6
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'

/* ── mocks ─────────────────────────────────────────────── */

const mockGetVCSTrigger = vi.fn()
const mockUpdateVCSTrigger = vi.fn()

vi.mock('@/services/workspace-api', () => ({
  workspaceApi: {
    getVCSTrigger: (...args: unknown[]) => mockGetVCSTrigger(...args),
    updateVCSTrigger: (...args: unknown[]) => mockUpdateVCSTrigger(...args),
  },
}))

import { VCSTriggerSettings } from '../src/components/workspace/VCSTriggerSettings'

const DEFAULT_SETTINGS = {
  trigger_type: 'branch' as const,
  trigger_enabled: true,
  file_trigger_enabled: false,
  file_trigger_patterns: [],
  pr_trigger_enabled: true,
  auto_apply_mode: 'disabled' as const,
  include_submodules: false,
}

/* ── tests ──────────────────────────────────────────────── */

describe('VCSTriggerSettings - 섹션 가시성 (Req 9.6)', () => {
  it('vcs_provider_id 없으면 렌더링하지 않음', () => {
    const { container } = render(
      <VCSTriggerSettings workspaceId="ws-1" hasVCSProvider={false} />,
    )
    expect(container.innerHTML).toBe('')
  })
})

describe('VCSTriggerSettings - 로딩 상태 (Req 9.5)', () => {
  beforeEach(() => {
    mockGetVCSTrigger.mockReturnValue(new Promise(() => {})) // never resolves
  })

  it('로딩 중 스켈레톤 표시', () => {
    render(<VCSTriggerSettings workspaceId="ws-1" hasVCSProvider={true} />)
    expect(screen.getByTestId('vcs-trigger-loading')).toBeDefined()
  })
})

describe('VCSTriggerSettings - 설정 표시 (Req 9.1)', () => {
  beforeEach(() => {
    mockGetVCSTrigger.mockResolvedValue({ data: DEFAULT_SETTINGS })
  })

  it('설정 로드 후 VCS 트리거 섹션 표시', async () => {
    render(<VCSTriggerSettings workspaceId="ws-1" hasVCSProvider={true} />)
    await waitFor(() => {
      expect(screen.getByTestId('vcs-trigger-settings')).toBeDefined()
    })
    expect(screen.getByText('VCS · 트리거')).toBeDefined()
  })

  it('트리거 타입 라디오 버튼 표시', async () => {
    render(<VCSTriggerSettings workspaceId="ws-1" hasVCSProvider={true} />)
    await waitFor(() => {
      expect(screen.getByTestId('vcs-trigger-settings')).toBeDefined()
    })
    expect(screen.getByLabelText('Branch')).toBeDefined()
    expect(screen.getByLabelText('Tag')).toBeDefined()
  })

  it('자동 적용은 이 카드가 아니라 「적용 · 승인」에서 정한다', async () => {
    render(<VCSTriggerSettings workspaceId="ws-1" hasVCSProvider={true} />)
    await waitFor(() => {
      expect(screen.getByTestId('vcs-trigger-settings')).toBeDefined()
    })
    expect(screen.queryByLabelText(/전체 자동/)).toBeNull()
    expect(screen.getByText(/적용 · 승인/)).toBeDefined()
  })
})

describe('VCSTriggerSettings - 파일 트리거 토글 (Req 9.2)', () => {
  beforeEach(() => {
    mockGetVCSTrigger.mockResolvedValue({
      data: { ...DEFAULT_SETTINGS, file_trigger_enabled: false },
    })
  })

  it('파일 트리거 비활성화 시 패턴 입력 숨김', async () => {
    render(<VCSTriggerSettings workspaceId="ws-1" hasVCSProvider={true} />)
    await waitFor(() => {
      expect(screen.getByTestId('vcs-trigger-settings')).toBeDefined()
    })
    expect(screen.queryByTestId('file-trigger-patterns')).toBeNull()
  })
})

describe('VCSTriggerSettings - 저장 (Req 9.3)', () => {
  beforeEach(() => {
    mockGetVCSTrigger.mockResolvedValue({ data: DEFAULT_SETTINGS })
    mockUpdateVCSTrigger.mockResolvedValue({ data: DEFAULT_SETTINGS })
  })

  it('저장 성공 시 성공 메시지 표시', async () => {
    render(<VCSTriggerSettings workspaceId="ws-1" hasVCSProvider={true} />)
    await waitFor(() => {
      expect(screen.getByTestId('vcs-trigger-settings')).toBeDefined()
    })

    fireEvent.click(screen.getByText('트리거 설정 저장'))

    await waitFor(() => {
      expect(screen.getByText('설정이 저장되었습니다.')).toBeDefined()
    })
  })
})

describe('VCSTriggerSettings - 유효성 에러 (Req 9.4)', () => {
  beforeEach(() => {
    mockGetVCSTrigger.mockResolvedValue({ data: DEFAULT_SETTINGS })
    mockUpdateVCSTrigger.mockRejectedValue({
      response: {
        status: 422,
        data: {
          detail: [
            { loc: ['body', 'trigger_type'], msg: "값은 'branch' 또는 'tag'이어야 합니다." },
          ],
        },
      },
    })
  })

  it('422 에러 시 필드별 에러 메시지 표시', async () => {
    render(<VCSTriggerSettings workspaceId="ws-1" hasVCSProvider={true} />)
    await waitFor(() => {
      expect(screen.getByTestId('vcs-trigger-settings')).toBeDefined()
    })

    fireEvent.click(screen.getByText('트리거 설정 저장'))

    await waitFor(() => {
      expect(screen.getByText("값은 'branch' 또는 'tag'이어야 합니다.")).toBeDefined()
    })
  })
})
