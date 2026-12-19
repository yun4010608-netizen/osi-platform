/**
 * Unit tests for VCSProviderForm – Connection Test & Delete UI
 * Requirements: 10.2, 10.3, 10.4, 10.6
 *
 * 1. Connection test success: shows "성공" badge and app_name
 * 2. Connection test failure: shows "실패" badge and error message
 * 3. Delete button click shows confirmation dialog
 * 4. Testing state: "연결 테스트" button is disabled
 * 5. Deleting state: "삭제" button is disabled
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, cleanup, fireEvent } from '@testing-library/react'

/* ── mocks ─────────────────────────────────────────────── */

let hookReturn: Record<string, unknown>
const mockToast = vi.fn()

vi.mock('@/hooks/useVCSProviders', () => ({
  useVCSProviders: () => hookReturn,
}))

vi.mock('@/hooks/use-toast', () => ({
  useToast: () => ({ toast: mockToast }),
}))

import { VCSProviderForm } from '../src/components/settings/VCSProviderForm'

/* ── helpers ────────────────────────────────────────────── */

const mockProvider = {
  id: 'provider-uuid-1',
  name: 'my-github-app',
  provider_type: 'github_app',
  app_id: 99999,
  app_name: 'org-app',
  installation_id: 42,
  created_at: '2024-06-01T00:00:00Z',
  updated_at: null,
  created_by: 'admin',
}

function makeHook(overrides: Partial<typeof hookReturn> = {}) {
  return {
    providers: [],
    loading: false,
    error: null,
    saving: false,
    deleting: false,
    testing: false,
    refetch: vi.fn(),
    getProvider: vi.fn().mockResolvedValue(mockProvider),
    createProvider: vi.fn().mockResolvedValue({}),
    updateProvider: vi.fn().mockResolvedValue({}),
    deleteProvider: vi.fn().mockResolvedValue(undefined),
    testConnection: vi.fn(),
    ...overrides,
  }
}

/** Wait for the edit form to finish loading provider data */
async function waitForEditFormLoaded() {
  await waitFor(() => {
    const nameInput = document.querySelector('#vcs-name') as HTMLInputElement
    expect(nameInput).not.toBeNull()
    expect(nameInput.value).toBe('my-github-app')
  })
}

beforeEach(() => {
  hookReturn = makeHook()
  mockToast.mockClear()
})

afterEach(() => {
  cleanup()
})

/* ── tests ──────────────────────────────────────────────── */

describe('VCSProviderForm - Connection test result display (Req 10.2, 10.3)', () => {
  it('shows success badge and app_name when connection test succeeds', async () => {
    hookReturn = makeHook({
      testConnection: vi.fn().mockResolvedValue({
        success: true,
        message: 'OK',
        app_name: 'my-app',
        permissions: { contents: 'read' },
      }),
    })

    render(<VCSProviderForm providerId="provider-uuid-1" onBack={vi.fn()} />)
    await waitForEditFormLoaded()

    const testBtn = screen.getByRole('button', { name: /연결 테스트/ })
    fireEvent.click(testBtn)

    await waitFor(() => {
      expect(screen.getByText('성공')).toBeDefined()
      expect(screen.getByText('my-app')).toBeDefined()
    })
  })

  it('shows failure badge and error message when connection test fails', async () => {
    hookReturn = makeHook({
      testConnection: vi.fn().mockResolvedValue({
        success: false,
        message: 'Auth failed',
      }),
    })

    render(<VCSProviderForm providerId="provider-uuid-1" onBack={vi.fn()} />)
    await waitForEditFormLoaded()

    const testBtn = screen.getByRole('button', { name: /연결 테스트/ })
    fireEvent.click(testBtn)

    await waitFor(() => {
      expect(screen.getByText('실패')).toBeDefined()
      expect(screen.getByText('Auth failed')).toBeDefined()
    })
  })
})

describe('VCSProviderForm - Delete confirmation dialog (Req 10.4)', () => {
  it('shows confirmation dialog when delete button is clicked', async () => {
    render(<VCSProviderForm providerId="provider-uuid-1" onBack={vi.fn()} />)
    await waitForEditFormLoaded()

    const deleteBtn = screen.getByRole('button', { name: /삭제/ })
    fireEvent.click(deleteBtn)

    await waitFor(() => {
      expect(screen.getByText('VCS Provider 삭제')).toBeDefined()
      expect(screen.getByText(/정말 삭제하시겠습니까/)).toBeDefined()
      expect(screen.getByRole('button', { name: '취소' })).toBeDefined()
    })
  })
})

describe('VCSProviderForm - Loading states (Req 10.6)', () => {
  it('disables connection test button when testing is true', async () => {
    hookReturn = makeHook({ testing: true })

    render(<VCSProviderForm providerId="provider-uuid-1" onBack={vi.fn()} />)
    await waitForEditFormLoaded()

    const testBtn = screen.getByRole('button', { name: /연결 테스트/ })
    expect(testBtn).toHaveProperty('disabled', true)

    // Verify loading spinner is shown
    const spinner = testBtn.querySelector('.animate-spin')
    expect(spinner).not.toBeNull()
  })

  it('disables delete button when deleting is true', async () => {
    hookReturn = makeHook({ deleting: true })

    render(<VCSProviderForm providerId="provider-uuid-1" onBack={vi.fn()} />)
    await waitForEditFormLoaded()

    const deleteBtn = screen.getByRole('button', { name: /삭제/ })
    expect(deleteBtn).toHaveProperty('disabled', true)

    // Verify loading spinner is shown
    const spinner = deleteBtn.querySelector('.animate-spin')
    expect(spinner).not.toBeNull()
  })
})
