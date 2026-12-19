/**
 * Feature: oauth-authentication, Property 3: 로그인 버튼 가시성은 프로바이더 목록에 의해 결정
 *
 * For any provider list, if "google" is included the Google login button
 * must be rendered; if "google" is NOT included the button must be hidden.
 *
 * **Validates: Requirements 2.2, 2.3**
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import * as fc from 'fast-check'

// Mock token-manager before any imports that depend on it
vi.mock('../src/services/token-manager', () => ({
  tokenManager: {
    getAccessToken: vi.fn().mockReturnValue(null),
    setAccessToken: vi.fn(),
    clearTokens: vi.fn(),
    waitForToken: vi.fn().mockRejectedValue(new Error('no session')),
    startProactiveRefresh: vi.fn(),
    stopProactiveRefresh: vi.fn(),
    registerRefreshFn: vi.fn(),
    _getIsRefreshing: vi.fn().mockReturnValue(false),
    _getRefreshTimerId: vi.fn().mockReturnValue(null),
  },
}))

vi.mock('../src/services/auth-api', () => ({
  authApi: {
    login: vi.fn(),
    me: vi.fn(),
    logout: vi.fn(),
    changePassword: vi.fn(),
    getProviders: vi.fn(),
  },
}))

import { authApi } from '../src/services/auth-api'
import { AuthProvider } from '../src/contexts/AuthContext'
import { LoginPage } from '../src/pages/LoginPage'
import type { AuthProvider as AuthProviderType } from '../src/types'

const mockAuthApi = authApi as unknown as {
  getProviders: ReturnType<typeof vi.fn>
}

/** Arbitrary for a non-google provider name */
const nonGoogleProviderNameArb = fc
  .string({ minLength: 1, maxLength: 20 })
  .filter((s) => s !== 'google' && /^[a-z0-9_-]+$/.test(s))

/** Arbitrary for a list of non-google providers */
const nonGoogleProvidersArb = fc.array(
  nonGoogleProviderNameArb.map(
    (name): AuthProviderType => ({
      name,
      display_name: name.charAt(0).toUpperCase() + name.slice(1),
      type: 'oauth2',
    }),
  ),
  { minLength: 0, maxLength: 5 },
)

function renderLoginPage() {
  return render(
    <MemoryRouter>
      <AuthProvider>
        <LoginPage />
      </AuthProvider>
    </MemoryRouter>,
  )
}

describe('Property 3: 로그인 버튼 가시성은 프로바이더 목록에 의해 결정', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('renders Google login button when "google" is in the provider list', { timeout: 30_000 }, async () => {
    await fc.assert(
      fc.asyncProperty(nonGoogleProvidersArb, async (otherProviders) => {
        vi.clearAllMocks()

        const googleProvider: AuthProviderType = {
          name: 'google',
          display_name: 'Google',
          type: 'oauth2',
        }

        // Insert google at a random position among other providers
        const providers = [...otherProviders, googleProvider]

        mockAuthApi.getProviders.mockResolvedValue({
          data: { providers, local_auth_enabled: true },
        })

        const { unmount } = renderLoginPage()

        await waitFor(() => {
          expect(screen.getByText('Google 계정으로 계속')).toBeDefined()
        })

        unmount()
      }),
      { numRuns: 20 },
    )
  })

  it('does NOT render Google login button when "google" is NOT in the provider list', { timeout: 30_000 }, async () => {
    await fc.assert(
      fc.asyncProperty(nonGoogleProvidersArb, async (providers) => {
        vi.clearAllMocks()

        mockAuthApi.getProviders.mockResolvedValue({
          data: { providers, local_auth_enabled: true },
        })

        const { unmount } = renderLoginPage()

        // Wait for providers to load (local login form should appear)
        await waitFor(() => {
          expect(screen.getByLabelText('사용자 이름')).toBeDefined()
        })

        // Google button must NOT be present
        expect(screen.queryByText('Google 계정으로 계속')).toBeNull()

        unmount()
      }),
      { numRuns: 20 },
    )
  })
})
