import api from './api'
import type { Organization, OrgMember, InviteOrgMemberRequest, RuntimeSettings } from '@/types'

export const orgApi = {
  getCurrent: () => api.get<Organization>('/v1/org'),
  // 응답은 {message, name}. 이름을 바꾸면 서버가 상태 파일 키를 옮긴다 (관리자만)
  update: (data: { name?: string; description?: string }) =>
    api.put<{ message: string; name: string }>('/v1/org', data),
  listMembers: () => api.get<OrgMember[]>('/v1/org/members'),
  inviteMember: (data: InviteOrgMemberRequest) =>
    api.post('/v1/org/members/invite', data),
  updateMemberRole: (username: string, role: 'owner' | 'admin' | 'member') =>
    api.put(`/v1/org/members/${username}/role`, { org_role: role }),
  removeMember: (username: string) =>
    api.delete(`/v1/org/members/${username}`),
  // Runtime settings
  getRuntimeSettings: () =>
    api.get<RuntimeSettings>('/v1/org/runtime-settings'),
  updateRuntimeSettings: (data: Partial<RuntimeSettings>) =>
    api.put<RuntimeSettings>('/v1/org/runtime-settings', data),
  // Multi-org ready
  list: () => api.get<Organization[]>('/v1/orgs'),
  switchOrg: (orgId: string) =>
    api.post<{ access_token: string }>(`/v1/orgs/${orgId}/switch`),
}
