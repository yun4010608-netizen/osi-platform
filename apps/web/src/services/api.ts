import axios from 'axios'
import { tokenManager } from './token-manager'

/**
 * Read a cookie value by name from document.cookie.
 */
function getCookie(name: string): string | null {
  const match = document.cookie.match(new RegExp(`(?:^|;\\s*)${name}=([^;]*)`))
  return match ? decodeURIComponent(match[1]) : null
}

const api = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL || '/api',
  headers: { 'Content-Type': 'application/json' },
  withCredentials: true,
})

// Request interceptor: attach Access Token from TokenManager + CSRF token from cookie
api.interceptors.request.use((config) => {
  const token = tokenManager.getAccessToken()
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }

  // Include CSRF token from cookie for state-changing requests
  const csrfToken = getCookie('osi_csrf_token')
  if (csrfToken) {
    config.headers['X-CSRF-Token'] = csrfToken
  }

  return config
})

// 401 이 "입력한 자격 증명이 틀렸다"는 뜻인 요청. 세션 만료가 아니므로 토큰을 갱신하거나 로그인 화면으로
// 새로 고치지 않고 오류를 호출한 쪽(로그인·OTP·비밀번호 변경 폼)에 넘겨 화면에 보이게 한다.
// 토큰 갱신 요청 자체도 여기서 다시 갱신하지 않는다.
const CREDENTIAL_PATHS = [
  '/v1/auth/login',
  '/v1/auth/otp/',
  '/v1/auth/change-password',
  '/v1/auth/token/refresh',
]

export function isCredentialRequest(url: string | undefined): boolean {
  return !!url && CREDENTIAL_PATHS.some((path) => url.includes(path))
}

// Response interceptor: queue on 401, refresh via TokenManager, retry
let isRefreshing = false
let failedQueue: Array<{
  resolve: (token: string) => void
  reject: (err: unknown) => void
}> = []

const processQueue = (error: unknown, token: string | null) => {
  failedQueue.forEach(({ resolve, reject }) => {
    if (token) resolve(token)
    else reject(error)
  })
  failedQueue = []
}

api.interceptors.response.use(
  (response) => response,
  async (error) => {
    const originalRequest = error.config

    if (
      error.response?.status === 401 &&
      !originalRequest._retry &&
      !isCredentialRequest(originalRequest.url)
    ) {
      // Queue subsequent 401s while a refresh is in flight
      if (isRefreshing) {
        return new Promise((resolve, reject) => {
          failedQueue.push({
            resolve: (token: string) => {
              originalRequest.headers.Authorization = `Bearer ${token}`
              resolve(api(originalRequest))
            },
            reject,
          })
        })
      }

      originalRequest._retry = true
      isRefreshing = true

      try {
        const newToken = await tokenManager.waitForToken()
        processQueue(null, newToken)
        originalRequest.headers.Authorization = `Bearer ${newToken}`
        return api(originalRequest)
      } catch (refreshError) {
        processQueue(refreshError, null)
        tokenManager.clearTokens()
        // 이미 로그인 화면이면 새로 고치지 않는다 (입력 중인 값과 오류 메시지가 사라진다)
        if (window.location.pathname !== '/login') {
          window.location.href = '/login'
        }
        return Promise.reject(refreshError)
      } finally {
        isRefreshing = false
      }
    }

    return Promise.reject(error)
  },
)

export default api
