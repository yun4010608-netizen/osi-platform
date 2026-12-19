package migration

import (
	"encoding/json"

	"osi/internal/pytime"
)

// 상태 (Python MigrationStatus)
const (
	statusPending    = "pending"
	statusInProgress = "in_progress"
	statusCompleted  = "completed"
	statusFailed     = "failed"
	statusSkipped    = "skipped"
)

// WorkspaceResult 는 Python WorkspaceMigrationResult 다 (필드 순서도 같다: migration_jobs.data 를 서로 읽는다).
type WorkspaceResult struct {
	WorkspaceID           string       `json:"workspace_id"`
	WorkspaceName         string       `json:"workspace_name"`
	Status                string       `json:"status"`
	TargetWorkspaceID     *string      `json:"target_workspace_id"`
	Error                 *string      `json:"error"`
	StartedAt             *pytime.Time `json:"started_at"`
	CompletedAt           *pytime.Time `json:"completed_at"`
	StateVersionsMigrated int          `json:"state_versions_migrated"`
	VariablesMigrated     int          `json:"variables_migrated"`
	RunsMigrated          int          `json:"runs_migrated"`
}

// Job 은 Python MigrationJob 이다.
type Job struct {
	ID                  string            `json:"id"`
	TFCOrganization     string            `json:"tfc_organization"`
	Status              string            `json:"status"`
	CreatedAt           pytime.Time       `json:"created_at"`
	UpdatedAt           *pytime.Time      `json:"updated_at"`
	CompletedAt         *pytime.Time      `json:"completed_at"`
	TotalWorkspaces     int               `json:"total_workspaces"`
	CompletedWorkspaces int               `json:"completed_workspaces"`
	FailedWorkspaces    int               `json:"failed_workspaces"`
	SkippedWorkspaces   int               `json:"skipped_workspaces"`
	WorkspaceResults    []WorkspaceResult `json:"workspace_results"`
}

// Report 는 Python MigrationReport 다.
type Report struct {
	JobID              string            `json:"job_id"`
	TFCOrganization    string            `json:"tfc_organization"`
	TotalWorkspaces    int               `json:"total_workspaces"`
	Successful         int               `json:"successful"`
	Failed             int               `json:"failed"`
	Skipped            int               `json:"skipped"`
	TotalStateVersions int               `json:"total_state_versions"`
	TotalVariables     int               `json:"total_variables"`
	TotalRuns          int               `json:"total_runs"`
	WorkspaceResults   []WorkspaceResult `json:"workspace_results"`
	GeneratedAt        pytime.Time       `json:"generated_at"`
}

// JobCreate 는 Python MigrationJobCreate 이자 큐 메시지의 본문이다 (job_id 를 더해 보낸다).
type JobCreate struct {
	TFCAPIKey         string   `json:"tfc_api_key"`
	TFCOrganization   string   `json:"tfc_organization"`
	WorkspaceIDs      []string `json:"workspace_ids"`
	IncludeRunHistory bool     `json:"include_run_history"`
	TargetProjectID   *string  `json:"target_project_id"`
	MaxConcurrent     *int64   `json:"max_concurrent"`
	VCSProviderID     *string  `json:"vcs_provider_id"`
}

// ValidateKeyResponse 는 Python ValidateKeyResponse 다.
type ValidateKeyResponse struct {
	Valid         bool           `json:"valid"`
	Organization  *string        `json:"organization"`
	Organizations []string       `json:"organizations"`
	Error         *string        `json:"error"`
	Permissions   map[string]any `json:"permissions"`
}

// TFC 응답 모델 (Python models/tfc.py, model_dump 그대로 응답에 쓴다)

type tfcWorkspace struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name"`
	TerraformVersion    *string         `json:"terraform_version"`
	WorkingDirectory    *string         `json:"working_directory"`
	VCSRepo             json.RawMessage `json:"vcs_repo"`
	Environment         *string         `json:"environment"`
	AutoApply           bool            `json:"auto_apply"`
	Description         *string         `json:"description"`
	ExecutionMode       *string         `json:"execution_mode"`
	FileTriggersEnabled bool            `json:"file_triggers_enabled"`
	TriggerPrefixes     []string        `json:"trigger_prefixes"`
	TriggerPatterns     []string        `json:"trigger_patterns"`
}

type tfcProject struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Description    *string `json:"description"`
	WorkspaceCount int     `json:"workspace_count"`
}

type tfcStateVersion struct {
	ID          string
	Serial      int
	DownloadURL *string
}

type tfcVariable struct {
	Key         string
	Value       *string
	Category    string
	HCL         bool
	Sensitive   bool
	Description *string
}

func ptr[T any](v T) *T { return &v }
