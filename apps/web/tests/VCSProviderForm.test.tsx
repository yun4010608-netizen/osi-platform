/**
 * Unit tests for VCSProviderForm UI
 * Requirements: 9.1, 9.6, 9.8
 *
 * 1. Create mode: all required/optional input fields exist
 * 2. Edit mode: sensitive fields have masked placeholder "••••••••"
 * 3. Saving state: submit button is disabled and shows loading indicator
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, cleanup } from '@testing-library/react'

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
    deleteProvider: vi.fn(),
    testConnection: vi.fn(),
    ...overrides,
  }
}

beforeEach(() => {
  hookReturn = makeHook()
  mockToast.mockClear()
})

afterEach(() => {
  cleanup()
})

/* ── tests ──────────────────────────────────────────────── */

describe('VCSProviderForm - Create mode fields (Req 9.1)', () => {
  it('renders all required and optional input fields', () => {
    render(<VCSProviderForm onBack={vi.fn()} />)

    // Required fields
    expect(document.querySelector('#vcs-name')).not.toBeNull()
    expect(document.querySelector('#vcs-app-id')).not.toBeNull()
    expect(document.querySelector('#vcs-app-name')).not.toBeNull()
    expect(document.querySelector('#vcs-private-key')).not.toBeNull()

    // Optional fields
    expect(document.querySelector('#vcs-webhook-secret')).not.toBeNull()
    expect(document.querySelector('#vcs-client-id')).not.toBeNull()
    expect(document.querySelector('#vcs-client-secret')).not.toBeNull()
    expect(document.querySelector('#vcs-installation-id')).not.toBeNull()
  })

  it('shows labels for all fields', () => {
    render(<VCSProviderForm onBack={vi.fn()} />)

    expect(screen.getByLabelText(/이름/)).toBeDefined()
    expect(screen.getByLabelText(/App ID/)).toBeDefined()
    expect(screen.getByLabelText(/App Name/)).toBeDefined()
    expect(screen.getByLabelText(/Private Key PEM/)).toBeDefined()
    expect(screen.getByLabelText(/Webhook Secret/)).toBeDefined()
    expect(screen.getByLabelText(/Client ID/)).toBeDefined()
    expect(screen.getByLabelText(/Client Secret/)).toBeDefined()
    expect(screen.getByLabelText(/Installation ID/)).toBeDefined()
  })
})

describe('VCSProviderForm - Edit mode masked placeholders (Req 9.6)', () => {
  it('sensitive fields show masked placeholder "••••••••" in edit mode', async () => {
    render(<VCSProviderForm providerId="provider-uuid-1" onBack={vi.fn()} />)

    // Wait for provider data to load
    await waitFor(() => {
      const nameInput = document.querySelector('#vcs-name') as HTMLInputElement
      expect(nameInput).not.toBeNull()
      expect(nameInput.value).toBe('my-github-app')
    })

    const privateKey = document.querySelector('#vcs-private-key') as HTMLTextAreaElement
    const webhookSecret = document.querySelector('#vcs-webhook-secret') as HTMLInputElement
    const clientSecret = document.querySelector('#vcs-client-secret') as HTMLInputElement

    expect(privateKey.placeholder).toBe('••••••••')
    expect(webhookSecret.placeholder).toBe('••••••••')
    expect(clientSecret.placeholder).toBe('••••••••')
  })
})

describe('VCSProviderForm - Saving state (Req 9.8)', () => {
  it('submit button is disabled and shows loading indicator when saving', () => {
    hookReturn = makeHook({ saving: true })
    render(<VCSProviderForm onBack={vi.fn()} />)

    const submitBtn = screen.getByRole('button', { name: /등록/ })
    expect(submitBtn.disabled).toBe(true)

    // Loader2 renders as an SVG with animate-spin class
    const spinner = submitBtn.querySelector('.animate-spin')
    expect(spinner).not.toBeNull()
  })

  it('submit button is disabled in edit mode when saving', async () => {
    hookReturn = makeHook({ saving: true })
    render(<VCSProviderForm providerId="provider-uuid-1" onBack={vi.fn()} />)

    await waitFor(() => {
      const nameInput = document.querySelector('#vcs-name') as HTMLInputElement
      expect(nameInput).not.toBeNull()
      expect(nameInput.value).toBe('my-github-app')
    })

    const submitBtn = screen.getByRole('button', { name: /수정/ })
    expect(submitBtn.disabled).toBe(true)

    const spinner = submitBtn.querySelector('.animate-spin')
    expect(spinner).not.toBeNull()
  })
})
