import api from './api'
import type { StateResourceListResponse } from '@/types'

export const stateApi = {
  listResources: (workspaceId: string) =>
    api.get<StateResourceListResponse>(`/v1/state/${workspaceId}/resources`),
}
