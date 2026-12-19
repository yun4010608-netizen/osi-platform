import api from './api'
import type {
  Project,
  ProjectTeamAssignment,
  ProjectUserAccess,
  PermissionLevel,
  Workspace,
  Variable,
  VariableCreate,
  VariableUpdate,
  Policy,
} from '@/types'

export const projectApi = {
  list: () => api.get<{ items: Project[]; total: number }>('/v1/projects'),
  get: (id: string) => api.get<Project>(`/v1/projects/${id}`),
  create: (data: { name: string; organization_id: string; default_role_arn?: string; tags?: string[] }) =>
    api.post<Project>('/v1/projects', data),
  update: (id: string, data: { name?: string; default_role_arn?: string | null; tags?: string[] }) =>
    api.patch<Project>(`/v1/projects/${id}`, data),
  delete: (id: string) => api.delete(`/v1/projects/${id}`),
  listWorkspaces: (id: string) =>
    api.get<Workspace[]>(`/v1/projects/${id}/workspaces`),
  listTeams: (id: string) =>
    api.get<{ items: ProjectTeamAssignment[]; total: number }>(`/v1/projects/${id}/team-access`),
  assignTeam: (projectId: string, teamId: string, accessLevel: string) =>
    api.post(`/v1/projects/${projectId}/team-access`, { team_id: teamId, access_level: accessLevel }),
  removeTeam: (projectId: string, teamId: string) =>
    api.delete(`/v1/projects/${projectId}/team-access/${teamId}`),

  // 프로젝트 정책 부착 (plan-policy-enforcement)
  listPolicies: (id: string) =>
    api.get<{ items: Policy[]; total: number }>(`/v1/projects/${id}/policies`),
  attachPolicy: (projectId: string, policyId: string) =>
    api.post(`/v1/projects/${projectId}/policies`, { policy_id: policyId }),
  detachPolicy: (projectId: string, policyId: string) =>
    api.delete(`/v1/projects/${projectId}/policies/${policyId}`),
  listEffectivePolicies: (id: string) =>
    api.get<{ policies: Policy[]; total: number }>(
      `/v1/projects/${id}/effective-policies`,
    ),

  // per-user 권한(tier 2) CRUD
  listUserAccess: (projectId: string) =>
    api.get<{ items: ProjectUserAccess[]; total: number }>(
      `/v1/projects/${projectId}/user-access`,
    ),
  grantUserAccess: (projectId: string, username: string, level: PermissionLevel) =>
    api.post<ProjectUserAccess>(`/v1/projects/${projectId}/user-access`, {
      username,
      permission_level: level,
    }),
  updateUserAccess: (projectId: string, username: string, level: PermissionLevel) =>
    api.patch<ProjectUserAccess>(`/v1/projects/${projectId}/user-access/${username}`, {
      permission_level: level,
    }),
  revokeUserAccess: (projectId: string, username: string) =>
    api.delete(`/v1/projects/${projectId}/user-access/${username}`),

  // Variable CRUD
  listVariables: (projectId: string) =>
    api.get<Variable[]>(`/v1/projects/${projectId}/variables`),
  createVariable: (projectId: string, data: VariableCreate) =>
    api.post<Variable>(`/v1/projects/${projectId}/variables`, data),
  updateVariable: (projectId: string, variableId: string, data: VariableUpdate) =>
    api.patch<Variable>(`/v1/projects/${projectId}/variables/${variableId}`, data),
  deleteVariable: (projectId: string, variableId: string) =>
    api.delete(`/v1/projects/${projectId}/variables/${variableId}`),
}
