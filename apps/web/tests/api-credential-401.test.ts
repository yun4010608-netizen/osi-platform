import { describe, it, expect, vi, beforeEach } from 'vitest'
import type { AxiosError, AxiosInstance, AxiosResponse, InternalAxiosRequestConfig } from 'axios'

/**
 * 로그인·OTP 가 401(자격 증명 틀림)을 받으면 토큰 갱신·로그인 화면 새로 고침 없이 오류를 그대로 넘긴다.
 * 예전에는 세션 만료로 보고 /login 으로 새로 고쳐 "로그인 실패" 가 보이지 않았다.
 */

const mockWaitForToken = vi.fn<() => Promise<string>>()
const mockClearTokens = vi.fn()

vi.mock('@/services/token-manager', () => ({
  tokenManager: {
    getAccessToken: () => null,
    waitForToken: (...args: unknown[]) => mockWaitForToken(...(args as [])),
    clearTokens: (...args: unknown[]) => mockClearTokens(...(args as [])),
    setAccessToken: vi.fn(),
    startProactiveRefresh: vi.fn(),
    stopProactiveRefresh: vi.fn(),
    registerRefreshFn: vi.fn(),
  },
}))

function reject401(detail: string) {
  return vi.fn().mockImplementation((config: InternalAxiosRequestConfig) => {
    const error = new Error('Unauthorized') as AxiosError
    error.response = {
      status: 401,
      data: { detail },
      headers: {},
      statusText: 'Unauthorized',
      config,
    } as AxiosResponse
    error.config = config
    return Promise.reject(error)
  })
}

function watchLocation(pathname: string) {
  const hrefSetter = vi.fn()
  const location = { pathname } as Location
  Object.defineProperty(location, 'href', { set: hrefSetter, get: () => '', configurable: true })
  Object.defineProperty(window, 'location', { get: () => location, configurable: true })
  return hrefSetter
}

describe('자격 증명 요청의 401', () => {
  let api: AxiosInstance

  beforeEach(async () => {
    vi.resetModules()
    mockWaitForToken.mockReset()
    mockClearTokens.mockReset()
    api = (await import('@/services/api')).default
  })

  it.each([
    ['/v1/auth/login', { username: 'yun', password: 'wrong' }],
    ['/v1/auth/otp/validate', { otp_token: 't', code: '000000' }],
    ['/v1/auth/otp/verify', { otp_token: 't', code: '000000' }],
    ['/v1/auth/change-password', { old_password: 'x', new_password: 'y' }],
  ])('%s 는 오류를 그대로 넘기고 갱신·새로 고침을 하지 않는다', async (url, body) => {
    const hrefSetter = watchLocation('/login')
    api.defaults.adapter = reject401('잘못된 사용자명 또는 비밀번호입니다.')

    const err = await api.post(url, body).catch((e: AxiosError) => e)

    expect((err as AxiosError).response?.status).toBe(401)
    expect(((err as AxiosError).response?.data as { detail: string }).detail).toBe(
      '잘못된 사용자명 또는 비밀번호입니다.',
    )
    expect(mockWaitForToken).not.toHaveBeenCalled()
    expect(mockClearTokens).not.toHaveBeenCalled()
    expect(hrefSetter).not.toHaveBeenCalled()
  })

  it('로그인 화면에서는 세션 갱신이 실패해도 새로 고치지 않는다', async () => {
    const hrefSetter = watchLocation('/login')
    mockWaitForToken.mockRejectedValue(new Error('refresh failed'))
    api.defaults.adapter = reject401('expired')

    await expect(api.get('/v1/auth/me')).rejects.toThrow()

    expect(mockClearTokens).toHaveBeenCalled()
    expect(hrefSetter).not.toHaveBeenCalled()
  })

  it('다른 화면에서 세션이 끝나면 로그인 화면으로 보낸다', async () => {
    const hrefSetter = watchLocation('/workspaces')
    mockWaitForToken.mockRejectedValue(new Error('refresh failed'))
    api.defaults.adapter = reject401('expired')

    await expect(api.get('/v1/workspaces')).rejects.toThrow()

    expect(hrefSetter).toHaveBeenCalledWith('/login')
  })
})
