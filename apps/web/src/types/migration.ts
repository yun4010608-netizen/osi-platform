/** TFC API Key 검증 응답 (위자드용) */
export interface ValidateKeyResponse {
  valid: boolean;
  organizations: string[];
  error?: string;
}

/** TFC 프로젝트 */
export interface TFCProject {
  id: string;
  name: string;
  description: string;
  workspace_count: number;
}

/** TFC 프로젝트 목록 응답 */
export interface TFCProjectListResponse {
  projects: TFCProject[];
  total: number;
}

/** TFC 워크스페이스 */
export interface TFCWorkspace {
  id: string;
  name: string;
  terraform_version: string;
  updated_at: string;
  vcs_repo?: {
    identifier: string;
    branch: string;
  };
}

/** 페이지네이션 메타 */
export interface PaginationMeta {
  page_number: number;
  page_size: number;
}

/** TFC 워크스페이스 목록 응답 */
export interface TFCWorkspaceListResponse {
  workspaces: TFCWorkspace[];
  total: number;
  pagination: PaginationMeta | null;
}

/** 마이그레이션 작업 생성 요청 */
export interface CreateJobRequest {
  tfc_api_key: string;
  tfc_organization: string;
  tfc_project_id: string;
  workspace_ids: string[];
  target_project_id: string;
  vcs_provider_id?: string;
}

/** 마이그레이션 작업 생성 응답 */
export interface CreateJobResponse {
  id: string;
  tfc_organization: string;
  status: MigrationStatus;
  total_workspaces: number;
}

/** 마이그레이션 상태 */
export type MigrationStatus = "pending" | "in_progress" | "completed" | "failed";

/** 워크스페이스별 마이그레이션 결과 */
export interface WorkspaceMigrationResult {
  workspace_id: string;
  workspace_name: string;
  status: MigrationStatus;
  target_workspace_id?: string;
  state_versions_migrated: number;
  variables_migrated: number;
  runs_migrated: number;
  error?: string;
  started_at?: string;
  completed_at?: string;
}

/** 작업 상태 응답 */
export interface JobStatusResponse {
  id: string;
  tfc_organization: string;
  status: MigrationStatus;
  total_workspaces: number;
  completed_workspaces: number;
  failed_workspaces: number;
  skipped_workspaces: number;
  workspace_results: WorkspaceMigrationResult[];
  created_at: string;
  updated_at?: string;
  completed_at?: string;
}

/** 작업 보고서 응답 */
export interface JobReportResponse {
  job_id: string;
  tfc_organization: string;
  total_workspaces: number;
  successful: number;
  failed: number;
  skipped: number;
  total_state_versions: number;
  total_variables: number;
  total_runs: number;
  workspace_results: WorkspaceMigrationResult[];
  generated_at: string;
}
