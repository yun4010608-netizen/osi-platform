/** OSI Platform roles */
export type OsiRole = 'administrator' | 'operator' | 'viewer'

/** OSI Platform permissions */
export type OsiPermission =
  | 'workspace:create' | 'workspace:read' | 'workspace:update' | 'workspace:delete'
  | 'run:create' | 'run:read' | 'run:approve' | 'run:cancel'
  | 'secret:create' | 'secret:read' | 'secret:delete'
  | 'project:create' | 'project:read' | 'project:update' | 'project:delete' | 'project:manage_teams' | 'project:manage_variables'
  | 'org:read' | 'org:update' | 'org:manage_members'
  | 'lock:force_unlock' | 'user:manage'
  /** 다중 승인 설정 (필요한 승인 수). 관리자만 */
  | 'workspace:manage_approvals'

/** 사용자가 속한 팀 요약 (프로필 표시용) */
export interface UserTeamSummary {
  id: string
  name: string
  /** 팀 내 역할 (팀 관리자 / 일반 멤버) */
  team_role: TeamRole
}

/** 사용자 */
export interface User {
  username: string
  name: string
  email: string
  role: OsiRole
  must_change_password: boolean
  /** 사용자가 속한 팀 목록 (auth /me 응답에 포함). */
  teams?: UserTeamSummary[]
}

/** 로그인 응답 */
export interface AuthResponse {
  access_token: string
  refresh_token: string
  token_type: string
  expires_in: number
  must_change_password: boolean
  user: Omit<User, 'must_change_password'>
  otp_required?: boolean
  otp_setup_required?: boolean
  otp_token?: string
}

/** 워크스페이스 */
export interface Workspace {
  id: string
  name: string
  description: string
  project_id?: string
  /** 목록 응답에만 온다 */
  project_name?: string
  organization_id?: string
  vcs_repo_url?: string
  vcs_branch?: string
  working_directory?: string
  opentofu_version?: string
  /** Plan 뒤 자동 적용: 항상 승인 · VCS push 만 · 전체 (승인 필수면 무시된다) */
  auto_apply_mode?: AutoApplyMode
  plan_ai_summary_enabled?: boolean
  /** AWS OIDC 로 맡을 역할 (없으면 프로젝트 기본 역할) */
  oidc_role_arn?: string | null
  /** apply 전에 서로 다른 사람의 승인이 required_approvals 만큼 필요한지 */
  approval_required?: boolean
  required_approvals?: number
  tags?: string[]
  last_run?: Run | null
  current_status?: RunStatus | null
  /** 목록에서만: 최근 Run (큐 대기 제외) 의 변경 수 */
  latest_run?: WorkspaceLatestRun | null
  /** 목록에서만: 지금 잠겼는지 (잠금 서비스를 모르면 null) */
  locked?: boolean | null
  created_at: string
  vcs_provider_id?: string
  updated_at: string
}

/** Run 의 승인 표 (누가 언제 승인했는지) */
export interface RunApproval {
  id: string
  run_id: string
  approver_id: string
  status: 'approved' | 'rejected' | 'pending'
  comment?: string | null
  created_at?: string | null
  responded_at?: string | null
}

/** 승인 응답. 승인 필수 워크스페이스에서 표가 모자라면 approved=false (HTTP 202) */
export interface ApproveRunResponse {
  run_id: string
  status: RunStatus
  approved: boolean
  approvals?: number
  required_approvals?: number
}

/** 목록에 보이는 최근 Run */
export interface WorkspaceLatestRun {
  id: string
  status: RunStatus
  operation: string
  resources_to_add: number
  resources_to_change: number
  resources_to_destroy: number
  created_at?: string | null
}

/** 워크스페이스 목록 응답 */
export interface WorkspaceListResponse {
  workspaces: Workspace[]
  total: number
  /** 상태 필터를 뺀 같은 조건의 개수: 상태별, all, idle, locked (잠금 서비스를 알 때) */
  status_counts?: Record<string, number>
}

/** 현재 사용자의 워크스페이스별 유효 권한 (백엔드 2-tier 인가 반영) */
export interface WorkspacePermissions {
  workspace_id: string
  actions: string[]
  can_manage_variables: boolean
}

/** Run 상태 */
export type RunStatus = 'queued' | 'pending' | 'running' | 'completed' | 'failed' | 'cancelled' | 'needs_confirmation' | 'applying' | 'policy_blocked'

/** Run 오퍼레이션 */
export type RunOperation = 'plan' | 'apply' | 'destroy'

/** Plan AI 요약 상태 */
export type PlanAiSummaryStatus =
  | 'none'
  | 'disabled'
  | 'pending'
  | 'ok'
  | 'error'
  | 'skipped'

/** Run */
export interface Run {
  id: string
  workspace_id: string
  workspace_name?: string
  operation: RunOperation
  status: RunStatus
  triggered_by: string
  is_speculative?: boolean
  vcs_metadata?: VCSRunMetadata | null
  plan_summary?: PlanSummary | null
  created_at: string
  started_at?: string | null
  /** plan 이 끝나 승인을 기다리기 시작한 때 (단계별 시각) */
  plan_finished_at?: string | null
  /** 승인되어 apply 로 넘어간 때 */
  apply_started_at?: string | null
  completed_at?: string | null
  duration_seconds?: number | null
  /** 실패 이유 (러너가 남긴 경우만) */
  error_message?: string | null
  plan_run_id?: string | null
  apply_run_id?: string | null
  target_resources?: string[]
  plan_output?: string | null
  apply_output?: string | null
  plan_ai_summary?: string | null
  plan_ai_summary_status?: PlanAiSummaryStatus
  plan_ai_summary_model?: string | null
  plan_ai_summary_generated_at?: string | null
  // 정책 검사 (plan-policy-enforcement). execution-engine이 기록, 읽기 전용.
  policy_status?: PolicyStatus
  policy_result?: string | null // JSON 문자열 (PolicyCheckResult)
}

/** Plan 요약 */
export interface PlanSummary {
  additions: number
  changes: number
  destructions: number
  resources?: ResourceChange[]
  /** 드리프트: Plan 의 refresh 가 찾은, 저장된 state 와 실제 리소스의 차이 (plan JSON 의 resource_drift) */
  drift?: ResourceChange[]
  has_output_changes?: boolean
}

/** 속성 변경 */
export interface AttributeChange {
  attribute: string
  old_value: unknown
  new_value: unknown
  is_sensitive?: boolean
  is_computed?: boolean
}

/** 리소스 변경 */
export interface ResourceChange {
  address: string
  type: string
  name: string
  action: 'create' | 'update' | 'delete' | 'replace' | 'no-op'
  is_security_sensitive?: boolean
  attribute_changes?: AttributeChange[]
}

/** 변수 */
export interface Variable {
  id: string
  key: string
  value?: string
  description?: string
  category: 'terraform' | 'env'
  sensitive: boolean
  hcl: boolean
  /** 서버가 주는 값 타입 (hcl 이면 HCL 변수) */
  variable_type?: 'string' | 'number' | 'boolean' | 'hcl'
}

/** 변수 생성 요청 */
export interface VariableCreate {
  key: string
  value?: string
  category: 'terraform' | 'env'
  variable_type?: 'string' | 'number' | 'boolean' | 'hcl'
  sensitive?: boolean
}

/** 변수 수정 요청 */
export interface VariableUpdate {
  key?: string
  value?: string
  category?: 'terraform' | 'env'
  variable_type?: 'string' | 'number' | 'boolean' | 'hcl'
  sensitive?: boolean
  hcl?: boolean
}

/** 변수 목록 응답 */
export interface VariableListResponse {
  items: Variable[]
  total: number
}

/** Google OAuth 설정 */
export interface GoogleOAuthConfig {
  enabled: boolean
  client_id: string
  client_secret: string
  allowed_domains: string[]
}

/** SAML 설정 */
export interface SAMLConfig {
  enabled: boolean
  entity_id: string
  sso_url: string
  slo_url?: string
  certificate: string
  name_id_format?: string
}

/** IdP 에 등록할 이 서비스(SP)의 값 */
export interface SAMLServiceProvider {
  entity_id: string
  acs_url: string
  metadata_url: string
}

/** 인증 설정 */
export interface AuthSettings {
  google_oauth: GoogleOAuthConfig | null
  saml: SAMLConfig | null
  local_auth_enabled: boolean
  email_whitelist: string[]
  session_timeout_minutes: number
  refresh_token_expire_days: number
}

/** 인증 설정 업데이트 요청 */
export interface AuthSettingsUpdate {
  google_oauth?: GoogleOAuthConfig
  local_auth_enabled?: boolean
  email_whitelist?: string[]
  session_timeout_minutes?: number
  refresh_token_expire_days?: number
}

/** 인증 프로바이더 */
export interface AuthProvider {
  name: string
  display_name: string
  type: 'oauth2' | 'saml'
}

/** 사용자 목록 아이템 (관리용) */
export interface UserListItem {
  username: string
  name: string
  email: string
  role: OsiRole
  is_active: boolean
  created_at: string
  last_login_at?: string | null
  otp_enabled: boolean
  otp_verified: boolean
}

/** 사용자 초대 요청 */
export interface InviteUserRequest {
  email: string
  name: string
  role: OsiRole
}

/** 팀 */
export interface Team {
  id: string
  name: string
  description: string
  members: TeamMember[]
  project_count: number
  created_at: string
  updated_at: string
}

/** 팀 내 역할 (팀 관리자 / 일반 멤버) */
export type TeamRole = 'admin' | 'member'

/** 팀 멤버 */
export interface TeamMember {
  username: string
  name: string
  email: string
  /** 전역 역할 (플랫폼 전체). team_role과 독립적이다. */
  role: OsiRole
  /** 팀 스코프 역할 (팀 관리자 부여/회수 대상). */
  team_role: TeamRole
  joined_at: string
}

/** 프로젝트 */
export interface Project {
  id: string
  /** 서버 ProjectResponse 와 같은 이름 */
  organization_id: string
  name: string
  /** 서버는 프로젝트 설명을 저장하지 않는다 (응답에 없음) */
  description?: string
  /** 이 프로젝트 워크스페이스가 기본으로 맡을 AWS 역할 */
  default_role_arn?: string | null
  workspace_count: number
  team_count: number
  tags?: string[]
  created_at: string
  updated_at: string
}

/** 프로젝트 팀 할당 */
export interface ProjectTeamAssignment {
  id: string
  project_id: string
  team_id: string
  /** 서버(auth-service)에서 해소한 팀 표시 이름. 해소 실패 시 null → team_id 폴백. */
  team_name?: string | null
  access_level: 'admin' | 'write' | 'plan' | 'read'
  created_at: string
  updated_at: string
}

/** per-user 권한 레벨 (2-tier 모델의 tier 2). */
export type PermissionLevel = 'read' | 'plan' | 'write' | 'admin'

/** 프로젝트 범위 per-user 권한 */
export interface ProjectUserAccess {
  id: string
  project_id: string
  username: string
  permission_level: PermissionLevel
  created_at: string
  updated_at: string
}

/** Organization */
export interface Organization {
  id: string
  name: string
  /** 이름 변경이 진행 중이거나 끊겨 이어받기를 기다리면 새 이름, 아니면 null */
  pending_name?: string | null
  description: string
  slug: string
  plan: 'free' | 'team' | 'enterprise'
  member_count: number
  project_count: number
  created_at: string
  updated_at: string
}

/** Organization 멤버 */
export interface OrgMember {
  username: string
  name: string
  email: string
  org_role: 'owner' | 'admin' | 'member'
  /** 서버가 역할 변경 · 제거 경로에서 실제로 찾는 값 (경로 이름은 username 이지만 user_id 로 비교한다) */
  user_id: string
  joined_at?: string
}

/** Organization 초대 요청 */
export interface InviteOrgMemberRequest {
  email: string
  org_role: 'admin' | 'member'
}

/** 조직 런타임 설정 */
export interface RuntimeSettings {
  max_concurrent_runs: number
  container_cpu_request: number
  container_cpu_limit: number
  container_memory_request_mb: number
  container_memory_limit_mb: number
  execution_timeout_seconds: number
}

/** API 에러 */
export interface ApiError {
  detail: string
  status?: number
}

/** 페이지네이션 */
export interface PaginatedResponse<T> {
  items: T[]
  total: number
  page: number
  per_page: number
}

/** TFC 마이그레이션 상태 */
export type MigrationStatus = 'pending' | 'in_progress' | 'completed' | 'failed' | 'skipped'

/** TFC 워크스페이스 */
export interface TFCWorkspace {
  id: string
  name: string
  terraform_version?: string
  working_directory?: string
  vcs_repo?: Record<string, unknown>
  auto_apply: boolean
  description?: string
}

/** 워크스페이스별 마이그레이션 결과 */
export interface WorkspaceMigrationResult {
  workspace_id: string
  workspace_name: string
  status: MigrationStatus
  target_workspace_id?: string
  error?: string
  state_versions_migrated: number
  variables_migrated: number
  runs_migrated: number
}

/** 마이그레이션 작업 */
export interface MigrationJob {
  id: string
  tfc_organization: string
  status: MigrationStatus
  created_at: string
  total_workspaces: number
  completed_workspaces: number
  failed_workspaces: number
  skipped_workspaces: number
  workspace_results: WorkspaceMigrationResult[]
}

/** 마이그레이션 보고서 */
export interface MigrationReport {
  job_id: string
  tfc_organization: string
  total_workspaces: number
  successful: number
  failed: number
  skipped: number
  total_state_versions: number
  total_variables: number
  total_runs: number
  workspace_results: WorkspaceMigrationResult[]
}

/** TFC API 키 검증 응답 */
export interface ValidateKeyResponse {
  valid: boolean
  organization?: string
  organizations: string[]
  error?: string
}

/** 글로벌 백엔드 설정 응답 */
export interface GlobalBackendSettings {
  s3_bucket: string
  s3_region: string
  s3_endpoint_url: string | null
  kms_key_id: string | null
  dynamodb_table: string
  dynamodb_region: string
  auth_mode: 'local' | 'oidc' | 'assume_role'
  aws_profile: string | null
  oidc_role_arn: string | null
  oidc_issuer_url: string | null
  assume_role_arn: string | null
  updated_at: string | null
  updated_by: string | null
}

/** 글로벌 백엔드 설정 업데이트 요청 */
export interface GlobalBackendSettingsUpdate {
  s3_bucket: string
  s3_region: string
  s3_endpoint_url?: string | null
  kms_key_id?: string | null
  dynamodb_table: string
  dynamodb_region: string
  auth_mode: 'local' | 'oidc' | 'assume_role'
  aws_profile?: string | null
  oidc_role_arn?: string | null
  oidc_issuer_url?: string | null
  assume_role_arn?: string | null
}

/** S3 연결 테스트 요청 */
export interface S3TestRequest {
  s3_bucket: string
  s3_region: string
  s3_endpoint_url?: string | null
}

/** DynamoDB 연결 테스트 요청 */
export interface DynamoDBTestRequest {
  dynamodb_table: string
  dynamodb_region: string
}

/** 연결 테스트 응답 */
export interface ConnectionTestResponse {
  success: boolean
  message: string
}

/** AWS 인증 테스트 요청 */
export interface AWSAuthTestRequest {
  auth_mode: 'local' | 'oidc' | 'assume_role'
  aws_profile?: string | null
  oidc_role_arn?: string | null
  oidc_issuer_url?: string | null
  assume_role_arn?: string | null
}

/** AWS 인증 테스트 응답 */
export interface AWSIdentityTestResponse {
  success: boolean
  message: string
  account_id?: string | null
  arn?: string | null
  user_id?: string | null
}

/** 정책 검사 상태 (plan-policy-enforcement) */
export type PolicyStatus = 'none' | 'passed' | 'blocked' | 'warned' | 'error'

/** 정책 강제 수준 */
export type PolicyEnforcementLevel = 'mandatory' | 'advisory'

/** 정책 적용 범위 */
export type PolicyScope = 'organization' | 'project'

/** 정책(Policy) */
export interface Policy {
  id: string
  organization_id: string
  name: string
  description: string
  rego: string
  enforcement_level: PolicyEnforcementLevel
  scope: PolicyScope
  enabled: boolean
  created_by?: string | null
  created_at: string
  updated_at?: string | null
}

/** 정책 생성 요청 */
export interface PolicyCreateRequest {
  name: string
  description?: string
  rego: string
  enforcement_level: PolicyEnforcementLevel
  scope: PolicyScope
  enabled?: boolean
}

/** 정책 수정 요청 */
export interface PolicyUpdateRequest {
  name?: string
  description?: string
  rego?: string
  enforcement_level?: PolicyEnforcementLevel
  scope?: PolicyScope
  enabled?: boolean
}

/** 정책 위반(또는 평가 오류) 상세 */
export interface PolicyViolation {
  policy_id: string
  policy_name: string
  enforcement_level: PolicyEnforcementLevel
  messages: string[]
  error?: string | null
}

/** 정책 검사 결과 (run.policy_result JSON을 파싱) */
export interface PolicyCheckResult {
  status: PolicyStatus
  evaluated: number
  violations: PolicyViolation[]
}

/** VCS Provider */
export interface VCSProvider {
  id: string
  name: string
  provider_type: string
  app_id: number
  app_name: string
  installation_id: number | null
  created_at: string
  updated_at: string | null
  created_by: string
}

/** VCS Provider 생성 요청 */
export interface VCSProviderCreateRequest {
  name: string
  app_id: number
  app_name: string
  private_key_pem: string
  webhook_secret?: string
  client_id?: string
  client_secret?: string
  installation_id?: number
}

/** VCS Provider 수정 요청 */
export interface VCSProviderUpdateRequest {
  name?: string
  app_id?: number
  app_name?: string
  private_key_pem?: string
  webhook_secret?: string
  client_id?: string
  client_secret?: string
  installation_id?: number
}

/** VCS 연결 테스트 결과 */
export interface VCSConnectionTestResult {
  success: boolean
  message: string
  app_name?: string
  permissions?: Record<string, string>
  installation_verified?: boolean
}

/** GitHub 저장소 */
export interface GitHubRepo {
  id: number
  full_name: string
  html_url: string
  default_branch: string
  private: boolean
  description: string | null
}

/** GitHub App Manifest Flow — prepare 응답 */
export interface ManifestPrepareResponse {
  manifest: string
  redirect_url: string
  state: string
}

/** GitHub App Manifest Flow — callback 요청 */
export interface ManifestCallbackRequest {
  code: string
  state: string
}

/** GitHub App Manifest Flow — callback 응답 */
export interface ManifestCallbackResponse {
  success: boolean
  provider_id?: string
  message: string
}

/** VCS Run 메타데이터 */
export interface VCSRunMetadata {
  commit_sha: string
  commit_message: string
  sender_username: string
  commit_date?: string
  pr_number?: number
  source_branch?: string
  target_branch?: string
}

/** VCS 트리거 설정 응답 */
export interface VCSTriggerSetting {
  trigger_type: 'branch' | 'tag'
  trigger_enabled: boolean
  file_trigger_enabled: boolean
  file_trigger_patterns: string[]
  pr_trigger_enabled: boolean
  auto_apply_mode: AutoApplyMode
  include_submodules: boolean
}

/** VCS 트리거 설정 업데이트 요청 */
export interface VCSTriggerSettingUpdate {
  trigger_type?: 'branch' | 'tag'
  trigger_enabled?: boolean
  file_trigger_enabled?: boolean
  file_trigger_patterns?: string[]
  pr_trigger_enabled?: boolean
  auto_apply_mode?: AutoApplyMode
  include_submodules?: boolean
}

/** State 버전 (목록 조회용) */
export interface StateVersion {
  id: string
  version_number: number
  serial: number
  run_id: string
  created_at: string
  workspace_id: string
}

/** State 버전 상세 (JSON 내용 포함) */
export interface StateVersionDetail extends StateVersion {
  state: Record<string, unknown>
}

/** 워크스페이스 리소스 항목 */
export interface ResourceItem {
  address: string
  type: string
  name: string
  provider: string
  attributes: Record<string, unknown>
}

/** 워크스페이스 탭 타입 */
export type WorkspaceTab = 'overview' | 'runs' | 'states' | 'variables' | 'settings'

/** 탭 메타데이터 (사이드바 메뉴 및 브레드크럼에서 사용) */
export interface WorkspaceTabMeta {
  key: WorkspaceTab
  label: string
  icon: React.ElementType
}

/** 프로젝트 탭 타입 */
export type ProjectTab = 'workspaces' | 'teams' | 'variables' | 'policies' | 'settings'

/** 프로젝트 탭 메타데이터 */
export interface ProjectTabMeta {
  key: ProjectTab
  label: string
  icon: React.ElementType
}

/** Token Scope 타입 */
export type TokenScopeType = 'organization' | 'project' | 'workspace'

/** API Token 생성 요청 */
export interface TokenCreateRequest {
  description: string
  expires_at?: string | null
  scope_type: TokenScopeType
  scope_resources: string[]
}

/** API Token 생성 응답 (평문 토큰 포함) */
export interface TokenCreateResponse {
  id: string
  token: string
  description: string
  scope_type: TokenScopeType
  scope_resources: string[]
  created_at: string
  expires_at: string
}

/** API Token 수정 요청 (부분 업데이트) */
export interface TokenUpdateRequest {
  description?: string
  scope_type?: TokenScopeType
  scope_resources?: string[]
}

/** API Token 목록 항목 */
export interface TokenListItem {
  id: string
  description: string
  scope_type: TokenScopeType
  scope_resources: string[]
  created_at: string
  expires_at: string
  last_used_at: string | null
  is_active: boolean
}

/** OTP 상태 */
export interface OTPStatus {
  otp_enabled: boolean
  otp_verified: boolean
  otp_created_at: string | null
  otp_last_used_at: string | null
  otp_failed_attempts: number
}

/** OTP 설정 응답 */
export interface OTPSetupResponse {
  qr_uri: string
  secret: string
  provisioning_uri?: string
  qr_data?: string
}

/** OTP 검증 응답 */
export interface OTPVerifyResponse {
  recovery_codes: string[]
  access_token?: string
  token_type?: string
  expires_in?: number
  must_change_password?: boolean
  user?: Omit<User, 'must_change_password'>
}

/** 서버 ResourceItem: 관리 리소스만 (데이터 소스는 빠진다) */
export interface StateResource {
  address: string
  type: string
  name: string
  provider: string
  attributes: Record<string, unknown>
}

/** State 리소스 목록 응답 */
export interface StateResourceListResponse {
  workspace_id: string
  resource_count: number
  resources: StateResource[]
  total: number
}

export type AutoApplyMode = 'disabled' | 'vcs' | 'all'
