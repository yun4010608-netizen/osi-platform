import api from './api'
import type {
  ValidateKeyResponse,
  TFCProjectListResponse,
  TFCWorkspaceListResponse,
  CreateJobRequest,
  CreateJobResponse,
  JobStatusResponse,
  JobReportResponse,
} from '@/types/migration'

export const migrationApi = {
  // ── Wizard API ────────────────────────────────────────
  validateKey: (apiKey: string, organization?: string) =>
    api.post<ValidateKeyResponse>('/v1/migration/validate-key', {
      api_key: apiKey,
      ...(organization ? { organization } : {}),
    }),

  listProjects: (apiKey: string, organization: string) =>
    api.get<TFCProjectListResponse>('/v1/migration/projects', {
      params: { api_key: apiKey, organization },
    }),

  listWorkspaces: (
    apiKey: string,
    projectId: string,
    organization: string,
    options?: { page_size?: number; page_number?: number; all?: boolean },
  ) =>
    api.get<TFCWorkspaceListResponse>(`/v1/migration/projects/${projectId}/workspaces`, {
      params: {
        api_key: apiKey,
        organization,
        page_size: options?.all ? undefined : (options?.page_size ?? 100),
        page_number: options?.all ? undefined : (options?.page_number ?? 1),
        ...(options?.all ? { all: true } : {}),
      },
    }),

  createJob: (payload: CreateJobRequest) =>
    api.post<CreateJobResponse>('/v1/migration/jobs', payload),

  getJobStatus: (jobId: string) =>
    api.get<JobStatusResponse>(`/v1/migration/jobs/${jobId}`),

  getJobReport: (jobId: string) =>
    api.get<JobReportResponse>(`/v1/migration/jobs/${jobId}/report`),

  getJob: (jobId: string) =>
    api.get(`/v1/migration/jobs/${jobId}`),

  getReport: (jobId: string) =>
    api.get(`/v1/migration/jobs/${jobId}/report`),

  rollback: (jobId: string) =>
    api.post(`/v1/migration/jobs/${jobId}/rollback`),
}
