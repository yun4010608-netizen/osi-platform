import api from './api'
import type { Team, TeamRole } from '@/types'

export const teamApi = {
  list: () => api.get<Team[]>('/v1/admin/teams'),
  get: (id: string) => api.get<Team>(`/v1/admin/teams/${id}`),
  create: (data: { name: string; description: string }) =>
    api.post<Team>('/v1/admin/teams', data),
  update: (id: string, data: { name?: string; description?: string }) =>
    api.put<Team>(`/v1/admin/teams/${id}`, data),
  delete: (id: string) => api.delete(`/v1/admin/teams/${id}`),
  addMember: (teamId: string, username: string) =>
    api.post(`/v1/admin/teams/${teamId}/members`, { username }),
  removeMember: (teamId: string, username: string) =>
    api.delete(`/v1/admin/teams/${teamId}/members/${username}`),
  /**
   * 팀 멤버의 팀 역할(team_role)을 변경한다 — 팀 관리자 부여/회수.
   * auth-service `PUT /v1/admin/teams/{teamId}/members/{username}/role` 로 프록시된다.
   */
  setMemberRole: (teamId: string, username: string, teamRole: TeamRole) =>
    api.put(`/v1/admin/teams/${teamId}/members/${username}/role`, { team_role: teamRole }),
}
