import api from './api'
import type { UserListItem, InviteUserRequest, OsiRole, OTPStatus } from '@/types'

export const userApi = {
  list: () => api.get<UserListItem[]>('/v1/admin/users'),
  invite: (data: InviteUserRequest) => api.post('/v1/admin/users/invite', data),
  updateRole: (username: string, role: OsiRole) =>
    api.put(`/v1/admin/users/${username}/role`, { role }),
  deactivate: (username: string) =>
    api.post(`/v1/admin/users/${username}/deactivate`),
  activate: (username: string) =>
    api.post(`/v1/admin/users/${username}/activate`),
  remove: (username: string) => api.delete(`/v1/admin/users/${username}`),

  // OTP 관리 (관리자용)
  getOtpStatus: (username: string) =>
    api.get<OTPStatus>(`/v1/admin/users/${username}/otp`),
  resetOtp: (username: string) =>
    api.post(`/v1/admin/users/${username}/otp/reset`),
  deleteOtp: (username: string) =>
    api.delete(`/v1/admin/users/${username}/otp`),
  disableOtp: (username: string) =>
    api.post(`/v1/admin/users/${username}/otp/disable`),
  enableOtp: (username: string) =>
    api.post(`/v1/admin/users/${username}/otp/enable`),
}
