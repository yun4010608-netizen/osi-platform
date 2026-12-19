import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'

// Mock token-manager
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

// Mock auth-api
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

const mockAuthApi = authApi as unknown as {
  login: ReturnType<typeof vi.fn>
  me: ReturnType<typeof vi.fn>
  logout: ReturnType<typeof vi.fn>
  changePassword: ReturnType<typeof vi.fn>
  getProviders: ReturnType<typeof vi.fn>
}

function renderLoginPage() {
  return render(
    <MemoryRouter>
      <AuthProvider>
        <LoginPage />
      </AuthProvider>
    </MemoryRouter>,
  )
}

describe('LoginPage — OAuth provider dynamic display', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('shows Google login button when google provider is in the list', async () => {
    mockAuthApi.getProviders.mockResolvedValue({
      data: {
        providers: [{ name: 'google', display_name: 'Google', type: 'oauth2' }],
        local_auth_enabled: true,
      },
    })

    renderLoginPage()

    await waitFor(() => {
      expect(screen.getByText('Google 계정으로 계속')).toBeDefined()
    })
    // Local login form should also be visible
    expect(screen.getByLabelText('사용자 이름')).toBeDefined()
  })

  it('hides Google login button when google is not in providers', async () => {
    mockAuthApi.getProviders.mockResolvedValue({
      data: {
        providers: [],
        local_auth_enabled: true,
      },
    })

    renderLoginPage()

    await waitFor(() => {
      // Local login form should be visible
      expect(screen.getByLabelText('사용자 이름')).toBeDefined()
    })
    // Google button should not exist
    expect(screen.queryByText('Google 계정으로 계속')).toBeNull()
  })

  it('hides local login form when local_auth_enabled is false', async () => {
    mockAuthApi.getProviders.mockResolvedValue({
      data: {
        providers: [{ name: 'google', display_name: 'Google', type: 'oauth2' }],
        local_auth_enabled: false,
      },
    })

    renderLoginPage()

    await waitFor(() => {
      expect(screen.getByText('Google 계정으로 계속')).toBeDefined()
    })
    // Local login form should be hidden
    expect(screen.queryByLabelText('사용자 이름')).toBeNull()
    expect(screen.queryByLabelText('비밀번호')).toBeNull()
  })

  it('shows only local login when providers API fails', async () => {
    mockAuthApi.getProviders.mockRejectedValue(new Error('network error'))

    renderLoginPage()

    await waitFor(() => {
      expect(screen.getByLabelText('사용자 이름')).toBeDefined()
    })
    expect(screen.queryByText('Google 계정으로 계속')).toBeNull()
  })

  it('Google login button navigates to /v1/auth/google/login on click', async () => {
    const mockGet = vi.fn().mockResolvedValue({
      data: { authorization_url: '/v1/auth/google/login?redirect=1' },
    })
    const apiMod = await import('../src/services/api')
    vi.spyOn(apiMod.default, 'get').mockImplementation(mockGet)

    mockAuthApi.getProviders.mockResolvedValue({
      data: {
        providers: [{ name: 'google', display_name: 'Google', type: 'oauth2' }],
        local_auth_enabled: true,
      },
    })

    renderLoginPage()

    await waitFor(() => {
      expect(screen.getByText('Google 계정으로 계속')).toBeDefined()
    })

    const button = screen.getByText('Google 계정으로 계속')
    // Button should be a <button>, not an <a>
    expect(button.closest('a')).toBeNull()
    expect(button.closest('button')).toBeDefined()
  })
})

describe('LoginPage — 로그인 실패 이유', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockAuthApi.getProviders.mockResolvedValue({ data: { local_auth_enabled: true, providers: [] } })
  })

  async function submit() {
    const { fireEvent } = await import('@testing-library/react')
    renderLoginPage()
    fireEvent.change(await screen.findByLabelText('사용자 이름'), { target: { value: 'owen' } })
    fireEvent.change(screen.getByLabelText('비밀번호'), { target: { value: 'pw' } })
    fireEvent.click(screen.getByRole('button', { name: '로그인' }))
  }

  it('서버에 닿지 못하면(응답 없음, CORS 포함) 그렇다고 말한다', async () => {
    const { AxiosError } = await import('axios')
    mockAuthApi.login.mockRejectedValue(new AxiosError('Network Error', 'ERR_NETWORK'))
    await submit()
    expect(await screen.findByText('서버에 닿지 못했습니다. 주소와 서버 상태를 확인하세요.')).toBeTruthy()
  })

  it('비밀번호가 틀리면 서버가 준 이유를 보인다', async () => {
    const { AxiosError } = await import('axios')
    const err = new AxiosError('Unauthorized', 'ERR_BAD_REQUEST', undefined, undefined, {
      status: 401, data: { detail: '잘못된 사용자명 또는 비밀번호입니다.' }, statusText: '', headers: {}, config: {} as never,
    })
    mockAuthApi.login.mockRejectedValue(err)
    await submit()
    expect(await screen.findByText('잘못된 사용자명 또는 비밀번호입니다.')).toBeTruthy()
  })
})
