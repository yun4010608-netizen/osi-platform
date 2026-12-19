import api from './api'
import type {
  AuthSettings,
  GoogleOAuthConfig,
  SAMLConfig,
  SAMLServiceProvider,
  GlobalBackendSettings,
  GlobalBackendSettingsUpdate,
  S3TestRequest,
  DynamoDBTestRequest,
  ConnectionTestResponse,
  AWSAuthTestRequest,
  AWSIdentityTestResponse,
  VCSProvider,
  VCSProviderCreateRequest,
  VCSProviderUpdateRequest,
  VCSConnectionTestResult,
  Policy,
  PolicyCreateRequest,
  PolicyUpdateRequest,
  ManifestPrepareResponse,
  ManifestCallbackRequest,
  ManifestCallbackResponse,
  GitHubRepo,
} from '@/types'

export const adminApi = {
  getAuthSettings: () => api.get<AuthSettings>('/v1/admin/auth/settings'),

  updateGoogleOAuth: (config: GoogleOAuthConfig) =>
    api.put('/v1/admin/auth/google', config),

  disableGoogleOAuth: () => api.delete('/v1/admin/auth/google'),

  updateSAML: (config: SAMLConfig) => api.put('/v1/admin/auth/saml', config),

  disableSAML: () => api.delete('/v1/admin/auth/saml'),

  testSAMLConnection: () => api.post<{ reachable: boolean; message: string }>('/v1/admin/auth/saml/test'),

  getSAMLServiceProvider: () => api.get<SAMLServiceProvider>('/v1/admin/auth/saml/service-provider'),

  getBackendSettings: () =>
    api.get<GlobalBackendSettings>('/v1/admin/backend-settings'),

  updateBackendSettings: (data: GlobalBackendSettingsUpdate) =>
    api.put<GlobalBackendSettings>('/v1/admin/backend-settings', data),

  testS3Connection: (data: S3TestRequest) =>
    api.post<ConnectionTestResponse>('/v1/admin/backend-settings/test-s3', data),

  testDynamoDBConnection: (data: DynamoDBTestRequest) =>
    api.post<ConnectionTestResponse>('/v1/admin/backend-settings/test-dynamodb', data),

  testAWSAuth: (data: AWSAuthTestRequest) =>
    api.post<AWSIdentityTestResponse>('/v1/admin/backend-settings/test-aws-auth', data),

  // VCS Provider API
  getVCSProviders: () => api.get<VCSProvider[]>('/v1/admin/vcs-providers'),

  getVCSProvider: (id: string) => api.get<VCSProvider>(`/v1/admin/vcs-providers/${id}`),

  createVCSProvider: (data: VCSProviderCreateRequest) =>
    api.post<VCSProvider>('/v1/admin/vcs-providers', data),

  updateVCSProvider: (id: string, data: VCSProviderUpdateRequest) =>
    api.put<VCSProvider>(`/v1/admin/vcs-providers/${id}`, data),

  deleteVCSProvider: (id: string) => api.delete(`/v1/admin/vcs-providers/${id}`),

  // Policy API (plan-policy-enforcement)
  getPolicies: () => api.get<Policy[]>('/v1/admin/policies'),

  getPolicy: (id: string) => api.get<Policy>(`/v1/admin/policies/${id}`),

  createPolicy: (data: PolicyCreateRequest) =>
    api.post<Policy>('/v1/admin/policies', data),

  updatePolicy: (id: string, data: PolicyUpdateRequest) =>
    api.put<Policy>(`/v1/admin/policies/${id}`, data),

  deletePolicy: (id: string) => api.delete(`/v1/admin/policies/${id}`),

  // 정책에 부착된 프로젝트 조회/설정 (정책 편집 화면 프로젝트 선택)
  getPolicyProjects: (id: string) =>
    api.get<{ items: { project_id: string; project_name: string }[]; total: number }>(
      `/v1/admin/policies/${id}/projects`,
    ),

  setPolicyProjects: (id: string, projectIds: string[]) =>
    api.put<{ items: { project_id: string; project_name: string }[]; total: number }>(
      `/v1/admin/policies/${id}/projects`,
      { project_ids: projectIds },
    ),

  testVCSConnection: (id: string) =>
    api.post<VCSConnectionTestResult>(`/v1/admin/vcs-providers/${id}/test-connection`),

  getVCSProviderRepos: (id: string, search?: string) =>
    api.get<GitHubRepo[]>(`/v1/admin/vcs-providers/${id}/repos`, {
      params: search ? { search } : undefined,
    }),

  // GitHub App Manifest Flow
  prepareManifest: (organization: string, callbackUrl: string) =>
    api.post<ManifestPrepareResponse>('/v1/admin/vcs-providers/manifest/prepare', {
      organization,
      callback_url: callbackUrl,
    }),

  manifestCallback: (data: ManifestCallbackRequest) =>
    api.post<ManifestCallbackResponse>('/v1/admin/vcs-providers/manifest/callback', data),
}
