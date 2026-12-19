import api from './api'
import type { Workspace, WorkspaceListResponse, WorkspacePermissions, Variable, VariableCreate, VariableUpdate, VariableListResponse, VCSTriggerSetting, VCSTriggerSettingUpdate, StateVersion, StateVersionDetail, ResourceItem } from '@/types'

export const workspaceApi = {
  list: (params?: { project_id?: string; name?: string; status?: string; locked?: boolean; limit?: number; offset?: number }) =>
    api.get<WorkspaceListResponse>('/v1/workspaces', { params }),

  get: (id: string) => api.get<Workspace>(`/v1/workspaces/${id}`),

  /** apply 전에 필요한 승인 수 (관리자만) */
  updateApprovalSettings: (id: string, data: { approval_required: boolean; required_approvals: number }) =>
    api.put<Workspace>(`/v1/workspaces/${id}/approval-settings`, data),

  create: (data: Partial<Workspace>) => api.post<Workspace>('/v1/workspaces', data),

  update: (id: string, data: Partial<Workspace>) =>
    api.put<Workspace>(`/v1/workspaces/${id}`, data),

  delete: (id: string) => api.delete(`/v1/workspaces/${id}`),

  // 현재 사용자의 이 워크스페이스에서의 유효 권한 (버튼 노출 게이팅용)
  getPermissions: (workspaceId: string) =>
    api.get<WorkspacePermissions>(`/v1/workspaces/${workspaceId}/permissions`),

  // Variable CRUD
  listVariables: (workspaceId: string) =>
    api.get<VariableListResponse>(`/v1/workspaces/${workspaceId}/variables`),

  createVariable: (workspaceId: string, data: VariableCreate) =>
    api.post<Variable>(`/v1/workspaces/${workspaceId}/variables`, data),

  updateVariable: (workspaceId: string, variableId: string, data: VariableUpdate) =>
    api.patch<Variable>(`/v1/workspaces/${workspaceId}/variables/${variableId}`, data),

  deleteVariable: (workspaceId: string, variableId: string) =>
    api.delete(`/v1/workspaces/${workspaceId}/variables/${variableId}`),

  // VCS Trigger Settings
  getVCSTrigger: (workspaceId: string) =>
    api.get<VCSTriggerSetting>(`/v1/workspaces/${workspaceId}/vcs-trigger`),

  updateVCSTrigger: (workspaceId: string, data: VCSTriggerSettingUpdate) =>
    api.patch<VCSTriggerSetting>(`/v1/workspaces/${workspaceId}/vcs-trigger`, data),

  // State Versions
  listStateVersions: (workspaceId: string) =>
    api.get<{ workspace_id: string; versions: StateVersion[]; total: number }>(`/v1/workspaces/${workspaceId}/state-versions`),

  getStateVersion: (workspaceId: string, versionId: string) =>
    api.get<StateVersionDetail>(`/v1/workspaces/${workspaceId}/state-versions/${versionId}`),

  downloadStateVersion: (workspaceId: string, versionId: string) =>
    api.get<Blob>(`/v1/workspaces/${workspaceId}/state-versions/${versionId}/download`, {
      responseType: 'blob',
    }),

  // Resources
  getResources: (workspaceId: string) =>
    api.get<{ workspace_id: string; resources: ResourceItem[]; total: number }>(`/v1/state/${workspaceId}/resources`),
}
