import api from './api'
import type { AuthResponse, User, AuthProvider, AuthSettings, AuthSettingsUpdate, OTPSetupResponse } from '@/types'

export const authApi = {
  login: (username: string, password: string) =>
    api.post<AuthResponse>('/v1/auth/login', { username, password }),

  /** 바꾸면 새 액세스 토큰을 준다 (임시 비밀번호 표시가 없는 토큰) */
  changePassword: (oldPassword: string, newPassword: string) =>
    api.post<{ message: string; access_token?: string; expires_in?: number }>('/v1/auth/change-password', {
      old_password: oldPassword,
      new_password: newPassword,
    }),

  me: () => api.get<User>('/v1/auth/me'),

  refreshToken: (refreshToken: string) =>
    api.post('/v1/auth/token/refresh', { refresh_token: refreshToken }),

  logout: () => api.post('/v1/auth/logout'),

  getProviders: () => api.get<{ providers: AuthProvider[]; local_auth_enabled: boolean }>('/v1/auth/providers'),

  /** 인증 설정 조회 */
  getAuthSettings: () => api.get<AuthSettings>('/v1/admin/auth/settings'),

  /** 인증 설정 업데이트 */
  updateAuthSettings: (data: AuthSettingsUpdate) =>
    api.put<AuthSettings>('/v1/admin/auth/settings', data),

  /** 로컬 인증 활성화/비활성화 */
  updateLocalAuth: (enabled: boolean) =>
    api.put<AuthSettings>('/v1/admin/auth/local', { enabled }),

  /** 이메일 화이트리스트 업데이트 */
  updateEmailWhitelist: (whitelist: string[]) =>
    api.put<AuthSettings>('/v1/admin/auth/email-whitelist', { email_whitelist: whitelist }),

  /** 세션 타임아웃 설정 업데이트 */
  updateSessionTimeout: (sessionTimeoutMinutes: number, refreshTokenExpireDays: number) =>
    api.put<AuthSettings>('/v1/admin/auth/session-timeout', {
      session_timeout_minutes: sessionTimeoutMinutes,
      refresh_token_expire_days: refreshTokenExpireDays,
    }),

  // OTP 사용자 셀프 서비스
  setupOtp: () =>
    api.post<OTPSetupResponse>('/v1/auth/otp/setup'),

  verifyOtp: (otpToken: string, code: string) =>
    api.post<AuthResponse>('/v1/auth/otp/verify', { otp_token: otpToken, code }),

  validateOtp: (otpToken: string, code: string) =>
    api.post<AuthResponse>('/v1/auth/otp/validate', { otp_token: otpToken, code }),
}
