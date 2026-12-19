import api from './api'

export interface LockInfo {
  workspace_id: string
  locked_by: string
  locked_at: string
  expires_at: string
  run_id?: string
  operation?: string
}

export interface LockResponse {
  locked: boolean
  lock_info?: LockInfo
  message: string
}

export const lockApi = {
  getStatus: (workspaceId: string) =>
    api.get<LockResponse>(`/v1/locks/${workspaceId}`),

  forceUnlock: (workspaceId: string) =>
    api.post<LockResponse>(`/v1/locks/${workspaceId}/force-unlock`),
}
