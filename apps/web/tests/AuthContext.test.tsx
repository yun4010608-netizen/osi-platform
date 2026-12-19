/* eslint-disable react-hooks/globals */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, act, waitFor } from '@testing-library/react'
import { AuthProvider, AuthContext, type AuthState } from '../src/contexts/AuthContext'
import { tokenManager } from '../src/services/token-manager'
import { useContext } from 'react'

// Mock auth-api
vi.mock('../src/services/auth-api', () => ({
  authApi: {
    login: vi.fn(),
    me: vi.fn(),
    logout: vi.fn(),
    changePassword: vi.fn(),
  },
}))

// Mock token-manager
vi.mock('../src/services/token-manager', () => ({
  tokenManager: {
    getAccessToken: vi.fn(),
    setAccessToken: vi.fn(),
    clearTokens: vi.fn(),
    waitForToken: vi.fn(),
    startProactiveRefresh: vi.fn(),
    stopProactiveRefresh: vi.fn(),
    registerRefreshFn: vi.fn(),
    _getIsRefreshing: vi.fn(),
    _getRefreshTimerId: vi.fn(),
  },
}))

import { authApi } from '../src/services/auth-api'

const mockAuthApi = authApi as unknown as {
  login: ReturnType<typeof vi.fn>
  me: ReturnType<typeof vi.fn>
  logout: ReturnType<typeof vi.fn>
  changePassword: ReturnType<typeof vi.fn>
}

const mockTokenManager = tokenManager as unknown as {
  getAccessToken: ReturnType<typeof vi.fn>
  setAccessToken: ReturnType<typeof vi.fn>
  clearTokens: ReturnType<typeof vi.fn>
  waitForToken: ReturnType<typeof vi.fn>
}

/** Helper component that exposes AuthState for assertions */
function AuthDisplay() {
  const auth = useContext(AuthContext)
  if (!auth) return <div data-testid="no-context" />
  return (
    <div>
      <span data-testid="authenticated">{String(auth.isAuthenticated)}</span>
      <span data-testid="loading">{String(auth.isLoading)}</span>
      <span data-testid="user">{auth.user ? auth.user.username : 'null'}</span>
    </div>
  )
}

const testUser = {
  username: 'testuser',
  name: 'Test User',
  email: 'test@example.com',
  role: 'administrator' as const,
  must_change_password: false,
}

describe('AuthContext — TokenManager integration', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    // Default: simulate an existing session via csrf_token cookie
    Object.defineProperty(document, 'cookie', { value: 'osi_csrf_token=abc', writable: true, configurable: true })
  })

  afterEach(() => {
    vi.restoreAllMocks()
    Object.defineProperty(document, 'cookie', { value: '', writable: true, configurable: true })
  })

  describe('initializeAuth on mount', () => {
    it('restores session via tokenManager.waitForToken + authApi.me', async () => {
      mockTokenManager.waitForToken.mockResolvedValue('restored-token')
      mockAuthApi.me.mockResolvedValue({ data: testUser })

      render(
        <AuthProvider>
          <AuthDisplay />
        </AuthProvider>,
      )

      await waitFor(() => {
        expect(screen.getByTestId('authenticated').textContent).toBe('true')
      })
      expect(screen.getByTestId('user').textContent).toBe('testuser')
      expect(mockTokenManager.waitForToken).toHaveBeenCalledOnce()
      expect(mockAuthApi.me).toHaveBeenCalledOnce()
    })

    it('clears tokens and sets unauthenticated when waitForToken fails', async () => {
      mockTokenManager.waitForToken.mockRejectedValue(new Error('no cookie'))

      render(
        <AuthProvider>
          <AuthDisplay />
        </AuthProvider>,
      )

      await waitFor(() => {
        expect(screen.getByTestId('loading').textContent).toBe('false')
      })
      expect(screen.getByTestId('authenticated').textContent).toBe('false')
      expect(screen.getByTestId('user').textContent).toBe('null')
      expect(mockTokenManager.clearTokens).toHaveBeenCalled()
    })

    it('uses in-memory token directly without refresh when token already exists', async () => {
      mockTokenManager.getAccessToken.mockReturnValue('existing-token')
      mockAuthApi.me.mockResolvedValue({ data: testUser })

      render(
        <AuthProvider>
          <AuthDisplay />
        </AuthProvider>,
      )

      await waitFor(() => {
        expect(screen.getByTestId('authenticated').textContent).toBe('true')
      })
      expect(screen.getByTestId('user').textContent).toBe('testuser')
      expect(mockTokenManager.waitForToken).not.toHaveBeenCalled()
      expect(mockAuthApi.me).toHaveBeenCalledOnce()
    })

    it('skips refresh when no csrf_token cookie and no in-memory token', async () => {
      Object.defineProperty(document, 'cookie', { value: '', writable: true, configurable: true })
      mockTokenManager.getAccessToken.mockReturnValue(null)

      render(
        <AuthProvider>
          <AuthDisplay />
        </AuthProvider>,
      )

      await waitFor(() => {
        expect(screen.getByTestId('loading').textContent).toBe('false')
      })
      expect(screen.getByTestId('authenticated').textContent).toBe('false')
      expect(screen.getByTestId('user').textContent).toBe('null')
      expect(mockTokenManager.waitForToken).not.toHaveBeenCalled()
      expect(mockAuthApi.me).not.toHaveBeenCalled()
    })

    it('clears tokens when me() fails after successful token refresh', async () => {
      mockTokenManager.waitForToken.mockResolvedValue('token')
      mockAuthApi.me.mockRejectedValue(new Error('unauthorized'))

      render(
        <AuthProvider>
          <AuthDisplay />
        </AuthProvider>,
      )

      await waitFor(() => {
        expect(screen.getByTestId('loading').textContent).toBe('false')
      })
      expect(screen.getByTestId('authenticated').textContent).toBe('false')
      expect(mockTokenManager.clearTokens).toHaveBeenCalled()
    })
  })

  describe('login', () => {
    it('stores access token via tokenManager.setAccessToken', async () => {
      // First, mount with failed init so we start unauthenticated
      mockTokenManager.waitForToken.mockRejectedValue(new Error('no session'))

      let authState: AuthState | null = null
      function Capture() {
        authState = useContext(AuthContext)
        return null
      }

      render(
        <AuthProvider>
          <Capture />
        </AuthProvider>,
      )

      await waitFor(() => {
        expect(authState?.isLoading).toBe(false)
      })

      // Now perform login
      mockAuthApi.login.mockResolvedValue({
        data: {
          access_token: 'new-access-token',
          refresh_token: 'new-refresh-token',
          token_type: 'bearer',
          expires_in: 1800,
          must_change_password: false,
          user: { username: 'testuser', name: 'Test User', email: 'test@example.com', role: 'administrator' },
        },
      })

      await act(async () => {
        await authState!.login('testuser', 'password123')
      })

      expect(mockTokenManager.setAccessToken).toHaveBeenCalledWith('new-access-token', 1800)
      expect(authState!.isAuthenticated).toBe(true)
    })

    it('does NOT use localStorage for token storage', async () => {
      mockTokenManager.waitForToken.mockRejectedValue(new Error('no session'))
      const setItemSpy = vi.spyOn(Storage.prototype, 'setItem')

      let authState: AuthState | null = null
      function Capture() {
        authState = useContext(AuthContext)
        return null
      }

      render(
        <AuthProvider>
          <Capture />
        </AuthProvider>,
      )

      await waitFor(() => {
        expect(authState?.isLoading).toBe(false)
      })

      mockAuthApi.login.mockResolvedValue({
        data: {
          access_token: 'tok',
          refresh_token: 'ref',
          token_type: 'bearer',
          expires_in: 1800,
          must_change_password: false,
          user: { username: 'u', name: 'U', email: 'u@e.com', role: 'viewer' },
        },
      })

      await act(async () => {
        await authState!.login('u', 'p')
      })

      expect(setItemSpy).not.toHaveBeenCalled()
    })
  })

  describe('logout', () => {
    it('calls tokenManager.clearTokens and authApi.logout', async () => {
      mockTokenManager.waitForToken.mockResolvedValue('token')
      mockAuthApi.me.mockResolvedValue({ data: testUser })
      mockAuthApi.logout.mockResolvedValue({})

      let authState: AuthState | null = null
      function Capture() {
        authState = useContext(AuthContext)
        return null
      }

      render(
        <AuthProvider>
          <Capture />
        </AuthProvider>,
      )

      await waitFor(() => {
        expect(authState?.isAuthenticated).toBe(true)
      })

      act(() => {
        authState!.logout()
      })

      expect(mockTokenManager.clearTokens).toHaveBeenCalled()
      expect(mockAuthApi.logout).toHaveBeenCalled()
      expect(authState!.isAuthenticated).toBe(false)
    })

    it('does NOT use localStorage.removeItem', async () => {
      mockTokenManager.waitForToken.mockResolvedValue('token')
      mockAuthApi.me.mockResolvedValue({ data: testUser })
      mockAuthApi.logout.mockResolvedValue({})
      const removeItemSpy = vi.spyOn(Storage.prototype, 'removeItem')

      let authState: AuthState | null = null
      function Capture() {
        authState = useContext(AuthContext)
        return null
      }

      render(
        <AuthProvider>
          <Capture />
        </AuthProvider>,
      )

      await waitFor(() => {
        expect(authState?.isAuthenticated).toBe(true)
      })

      act(() => {
        authState!.logout()
      })

      expect(removeItemSpy).not.toHaveBeenCalled()
    })
  })

  describe('loginWithGoogle', () => {
    it('redirects to Google OAuth login endpoint', async () => {
      mockTokenManager.waitForToken.mockRejectedValue(new Error('no session'))

      let authState: AuthState | null = null
      function Capture() {
        authState = useContext(AuthContext)
        return null
      }

      // Mock window.location.href
      const originalLocation = window.location
      const locationMock = { ...originalLocation, href: '' }
      Object.defineProperty(window, 'location', {
        value: locationMock,
        writable: true,
      })

      render(
        <AuthProvider>
          <Capture />
        </AuthProvider>,
      )

      await waitFor(() => {
        expect(authState?.isLoading).toBe(false)
      })

      await act(async () => {
        await authState!.loginWithGoogle()
      })

      expect(locationMock.href).toContain('/v1/auth/google/login')

      // Restore
      Object.defineProperty(window, 'location', {
        value: originalLocation,
        writable: true,
      })
    })
  })
})
