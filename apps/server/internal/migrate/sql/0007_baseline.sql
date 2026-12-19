-- 기준선: Alembic 0007 이 빈 MySQL 8.4 에 만든 스키마 (mysqldump --no-data --compact, alembic_version 빼고, 2026-12-18).
-- 빈 DB 에만 쓴다 (migrate.Upgrade). 고치지 않는다 — 스키마를 바꾸려면 새 판(0008_*.sql)을 더한다.
CREATE TABLE `api_tokens` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `user_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `description` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `token_hash` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL,
  `scope_type` enum('organization','project','workspace','team') COLLATE utf8mb4_unicode_ci NOT NULL,
  `scope_resources` json DEFAULT NULL,
  `created_at` datetime NOT NULL,
  `expires_at` datetime NOT NULL,
  `last_used_at` datetime DEFAULT NULL,
  `is_active` tinyint(1) NOT NULL,
  `revoked_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `ix_api_tokens_token_hash` (`token_hash`),
  KEY `ix_api_tokens_user_id` (`user_id`),
  CONSTRAINT `api_tokens_ibfk_1` FOREIGN KEY (`user_id`) REFERENCES `auth_users` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `approvals` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `run_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `approver_id` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `approver_email` varchar(320) COLLATE utf8mb4_unicode_ci NOT NULL,
  `status` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `comment` text COLLATE utf8mb4_unicode_ci,
  `created_at` datetime DEFAULT NULL,
  `responded_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_approvals_run_approver` (`run_id`,`approver_id`),
  KEY `ix_approvals_approver_id` (`approver_id`),
  KEY `ix_approvals_run_id` (`run_id`),
  CONSTRAINT `approvals_ibfk_1` FOREIGN KEY (`run_id`) REFERENCES `runs` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `auth_settings` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `settings_json` text COLLATE utf8mb4_unicode_ci NOT NULL,
  `updated_at` datetime DEFAULT NULL,
  `updated_by` varchar(255) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `auth_teams` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `name` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `description` varchar(500) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `members` json DEFAULT NULL,
  `created_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `auth_users` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `username` varchar(150) COLLATE utf8mb4_unicode_ci NOT NULL,
  `email` varchar(320) COLLATE utf8mb4_unicode_ci NOT NULL,
  `name` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `password_hash` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `role` varchar(50) COLLATE utf8mb4_unicode_ci NOT NULL,
  `must_change_password` tinyint(1) DEFAULT NULL,
  `auth_provider` varchar(50) COLLATE utf8mb4_unicode_ci NOT NULL,
  `is_active` tinyint(1) DEFAULT NULL,
  `created_at` datetime DEFAULT NULL,
  `last_login_at` datetime DEFAULT NULL,
  `otp_enabled` tinyint(1) DEFAULT NULL,
  `otp_verified` tinyint(1) DEFAULT NULL,
  `otp_secret` varchar(64) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `otp_created_at` datetime DEFAULT NULL,
  `otp_last_used_at` datetime DEFAULT NULL,
  `otp_failed_attempts` int DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `ix_auth_users_email` (`email`),
  UNIQUE KEY `ix_auth_users_username` (`username`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `backend_configs` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `workspace_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `profile_name` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `s3_bucket` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `s3_region` varchar(50) COLLATE utf8mb4_unicode_ci NOT NULL,
  `s3_prefix` varchar(500) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `dynamodb_table` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime DEFAULT NULL,
  `updated_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `ix_backend_configs_workspace_id` (`workspace_id`),
  CONSTRAINT `backend_configs_ibfk_1` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `global_backend_settings` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `s3_bucket` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `s3_region` varchar(50) COLLATE utf8mb4_unicode_ci NOT NULL,
  `s3_endpoint_url` varchar(500) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `kms_key_id` varchar(500) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `dynamodb_table` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `dynamodb_region` varchar(50) COLLATE utf8mb4_unicode_ci NOT NULL,
  `auth_mode` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `aws_profile` varchar(255) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `oidc_role_arn` varchar(500) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `oidc_issuer_url` varchar(500) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `assume_role_arn` varchar(500) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `state_retention_days` int NOT NULL,
  `auto_cleanup_enabled` tinyint(1) NOT NULL,
  `updated_at` datetime DEFAULT NULL,
  `updated_by` varchar(255) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `migration_jobs` (
  `id` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL,
  `tfc_organization` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `status` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime NOT NULL,
  `updated_at` datetime DEFAULT NULL,
  `data` longtext COLLATE utf8mb4_unicode_ci NOT NULL,
  PRIMARY KEY (`id`),
  KEY `ix_migration_jobs_created_at` (`created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `oidc_keys` (
  `key_id` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL,
  `public_key_pem` varchar(2048) COLLATE utf8mb4_unicode_ci NOT NULL,
  `encrypted_private_key` blob NOT NULL,
  `encryption_iv` tinyblob NOT NULL,
  `encryption_tag` tinyblob NOT NULL,
  `algorithm` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL,
  `key_size` varchar(8) COLLATE utf8mb4_unicode_ci NOT NULL,
  `is_active` tinyint(1) NOT NULL,
  `is_current` tinyint(1) NOT NULL,
  `is_previous` tinyint(1) NOT NULL,
  `previous_expires_at` datetime DEFAULT NULL,
  `created_at` datetime NOT NULL,
  `rotated_at` datetime DEFAULT NULL,
  PRIMARY KEY (`key_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `org_memberships` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `organization_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `user_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `org_role` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_org_user` (`organization_id`,`user_id`),
  KEY `ix_org_memberships_organization_id` (`organization_id`),
  KEY `ix_org_memberships_user_id` (`user_id`),
  CONSTRAINT `org_memberships_ibfk_1` FOREIGN KEY (`organization_id`) REFERENCES `organizations` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `organizations` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `name` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `slug` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `default_terraform_version` varchar(50) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `cost_estimation_enabled` tinyint(1) DEFAULT NULL,
  `created_at` datetime DEFAULT NULL,
  `max_concurrent_runs` int NOT NULL,
  `container_cpu_limit` float NOT NULL,
  `container_memory_limit_mb` int NOT NULL,
  `container_cpu_request` float NOT NULL,
  `container_memory_request_mb` int NOT NULL,
  `execution_timeout_seconds` int NOT NULL,
  `pending_name` varchar(255) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `ix_organizations_slug` (`slug`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `platform_settings` (
  `name` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL,
  `value` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime NOT NULL,
  PRIMARY KEY (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `policies` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `organization_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `name` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `description` varchar(1000) COLLATE utf8mb4_unicode_ci NOT NULL,
  `rego` text COLLATE utf8mb4_unicode_ci NOT NULL,
  `enforcement_level` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL,
  `scope` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL,
  `enabled` tinyint(1) NOT NULL,
  `created_by` varchar(255) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `created_at` datetime DEFAULT NULL,
  `updated_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `ix_policies_organization_id` (`organization_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `project_access` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `project_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `team_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `access_level` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime DEFAULT NULL,
  `updated_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_project_team` (`project_id`,`team_id`),
  KEY `ix_project_access_project_id` (`project_id`),
  KEY `ix_project_access_team_id` (`team_id`),
  CONSTRAINT `project_access_ibfk_1` FOREIGN KEY (`project_id`) REFERENCES `projects` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `project_policy` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `project_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `policy_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_project_policy` (`project_id`,`policy_id`),
  KEY `ix_project_policy_policy_id` (`policy_id`),
  KEY `ix_project_policy_project_id` (`project_id`),
  CONSTRAINT `project_policy_ibfk_1` FOREIGN KEY (`policy_id`) REFERENCES `policies` (`id`),
  CONSTRAINT `project_policy_ibfk_2` FOREIGN KEY (`project_id`) REFERENCES `projects` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `project_user_permission` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `project_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `username` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `permission_level` varchar(10) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime DEFAULT NULL,
  `updated_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_project_user` (`project_id`,`username`),
  KEY `ix_project_user_permission_project_id` (`project_id`),
  KEY `ix_project_user_permission_username` (`username`),
  CONSTRAINT `project_user_permission_ibfk_1` FOREIGN KEY (`project_id`) REFERENCES `projects` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `projects` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `name` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `organization_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `default_role_arn` varchar(2048) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `owner` varchar(255) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `tags` json DEFAULT NULL,
  `created_at` datetime DEFAULT NULL,
  `updated_at` datetime DEFAULT NULL,
  `deleted_at` datetime DEFAULT NULL,
  `active_unique_key` varchar(1) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_project_name_org` (`name`,`organization_id`,`active_unique_key`),
  KEY `ix_projects_organization_id` (`organization_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `run_logs` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `run_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `timestamp` datetime NOT NULL,
  `level` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `message` text COLLATE utf8mb4_unicode_ci NOT NULL,
  `extra` json DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `ix_run_logs_run_id` (`run_id`),
  CONSTRAINT `run_logs_ibfk_1` FOREIGN KEY (`run_id`) REFERENCES `runs` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `runs` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `workspace_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `operation` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `target_resources` json DEFAULT NULL,
  `status` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `triggered_by` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `message` text COLLATE utf8mb4_unicode_ci,
  `is_speculative` tinyint(1) NOT NULL,
  `vcs_metadata` json DEFAULT NULL,
  `user_id` varchar(64) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `organization_id` varchar(64) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `project_id` varchar(64) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `queue_position` int NOT NULL,
  `container_id` varchar(128) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `plan_run_id` varchar(64) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `auto_apply` varchar(5) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `priority` int NOT NULL,
  `started_at` datetime DEFAULT NULL,
  `completed_at` datetime DEFAULT NULL,
  `duration_seconds` int DEFAULT NULL,
  `output` text COLLATE utf8mb4_unicode_ci,
  `plan_output` text COLLATE utf8mb4_unicode_ci,
  `apply_output` text COLLATE utf8mb4_unicode_ci,
  `error_message` text COLLATE utf8mb4_unicode_ci,
  `resources_to_add` int DEFAULT NULL,
  `resources_to_change` int DEFAULT NULL,
  `resources_to_destroy` int DEFAULT NULL,
  `plan_ai_summary` text COLLATE utf8mb4_unicode_ci,
  `plan_ai_summary_status` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL,
  `plan_ai_summary_model` varchar(128) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `plan_ai_summary_generated_at` datetime DEFAULT NULL,
  `policy_status` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL,
  `policy_result` text COLLATE utf8mb4_unicode_ci,
  `estimated_monthly_cost` decimal(12,2) DEFAULT NULL,
  `cost_delta` decimal(12,2) DEFAULT NULL,
  `approval_status` varchar(20) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `state_version_id` varchar(255) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `lock_id` varchar(255) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `created_by` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime DEFAULT NULL,
  `plan_finished_at` datetime DEFAULT NULL,
  `apply_started_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `ix_runs_created_by` (`created_by`),
  KEY `ix_runs_workspace_id` (`workspace_id`),
  CONSTRAINT `runs_ibfk_1` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `secret_metadata` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `name` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `scope` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `scope_id` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL,
  `sensitive` tinyint(1) NOT NULL,
  `description` text COLLATE utf8mb4_unicode_ci,
  `path` varchar(512) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime NOT NULL,
  `updated_at` datetime NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `path` (`path`),
  KEY `ix_secret_metadata_scope` (`scope`),
  KEY `ix_secret_metadata_scope_id` (`scope_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `secret_values` (
  `path` varchar(512) COLLATE utf8mb4_unicode_ci NOT NULL,
  `data` text COLLATE utf8mb4_unicode_ci NOT NULL,
  PRIMARY KEY (`path`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `variable_set_assignments` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `variable_set_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `workspace_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `ix_variable_set_assignments_variable_set_id` (`variable_set_id`),
  KEY `ix_variable_set_assignments_workspace_id` (`workspace_id`),
  CONSTRAINT `variable_set_assignments_ibfk_1` FOREIGN KEY (`variable_set_id`) REFERENCES `variable_sets` (`id`),
  CONSTRAINT `variable_set_assignments_ibfk_2` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `variable_sets` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `name` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `description` text COLLATE utf8mb4_unicode_ci,
  `organization_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime DEFAULT NULL,
  `updated_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `ix_variable_sets_organization_id` (`organization_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `variables` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `key` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `value` text COLLATE utf8mb4_unicode_ci,
  `category` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `variable_type` varchar(20) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `sensitive` tinyint(1) DEFAULT NULL,
  `scope` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `scope_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `project_id` varchar(36) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `created_at` datetime DEFAULT NULL,
  `updated_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `ix_variables_project_id` (`project_id`),
  KEY `ix_variables_scope_id` (`scope_id`),
  CONSTRAINT `variables_ibfk_1` FOREIGN KEY (`project_id`) REFERENCES `projects` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `vcs_providers` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `name` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `provider_type` varchar(50) COLLATE utf8mb4_unicode_ci NOT NULL,
  `app_id` int NOT NULL,
  `app_name` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `private_key_pem` text COLLATE utf8mb4_unicode_ci NOT NULL,
  `webhook_secret` varchar(500) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `client_id` varchar(255) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `client_secret` varchar(500) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `installation_id` int DEFAULT NULL,
  `created_at` datetime DEFAULT NULL,
  `updated_at` datetime DEFAULT NULL,
  `created_by` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `webhook_events` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `delivery_id` varchar(100) COLLATE utf8mb4_unicode_ci NOT NULL,
  `event_type` varchar(50) COLLATE utf8mb4_unicode_ci NOT NULL,
  `status` varchar(20) COLLATE utf8mb4_unicode_ci NOT NULL,
  `payload` json NOT NULL,
  `result` json DEFAULT NULL,
  `error_message` text COLLATE utf8mb4_unicode_ci,
  `retry_count` int NOT NULL,
  `max_retries` int NOT NULL,
  `created_at` datetime DEFAULT NULL,
  `processed_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `ix_webhook_events_delivery_id` (`delivery_id`),
  KEY `ix_webhook_events_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `workspace_access` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `workspace_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `team_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `permissions` json DEFAULT NULL,
  `created_at` datetime DEFAULT NULL,
  `updated_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_workspace_team` (`workspace_id`,`team_id`),
  KEY `ix_workspace_access_team_id` (`team_id`),
  KEY `ix_workspace_access_workspace_id` (`workspace_id`),
  CONSTRAINT `workspace_access_ibfk_1` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `workspace_user_permission` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `workspace_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `username` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `permission_level` varchar(10) COLLATE utf8mb4_unicode_ci NOT NULL,
  `created_at` datetime DEFAULT NULL,
  `updated_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_workspace_user` (`workspace_id`,`username`),
  KEY `ix_workspace_user_permission_username` (`username`),
  KEY `ix_workspace_user_permission_workspace_id` (`workspace_id`),
  CONSTRAINT `workspace_user_permission_ibfk_1` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE `workspaces` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `name` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `description` varchar(1000) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `vcs_provider_id` varchar(36) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `vcs_repo_url` varchar(500) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `vcs_branch` varchar(255) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `opentofu_version` varchar(50) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `working_directory` varchar(500) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `tags` json DEFAULT NULL,
  `project_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `organization_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL,
  `oidc_role_arn` varchar(2048) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  `trigger_type` varchar(10) COLLATE utf8mb4_unicode_ci NOT NULL,
  `trigger_enabled` tinyint(1) NOT NULL,
  `file_trigger_enabled` tinyint(1) NOT NULL,
  `file_trigger_patterns` json NOT NULL,
  `pr_trigger_enabled` tinyint(1) NOT NULL,
  `auto_apply_mode` varchar(10) COLLATE utf8mb4_unicode_ci NOT NULL,
  `include_submodules` tinyint(1) NOT NULL,
  `approval_required` tinyint(1) NOT NULL,
  `required_approvals` int NOT NULL,
  `plan_ai_summary_enabled` tinyint(1) NOT NULL,
  `created_at` datetime DEFAULT NULL,
  `updated_at` datetime DEFAULT NULL,
  `deleted_at` datetime DEFAULT NULL,
  `active_unique_key` varchar(1) COLLATE utf8mb4_unicode_ci DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_workspace_name_org` (`name`,`organization_id`,`active_unique_key`),
  KEY `ix_workspaces_organization_id` (`organization_id`),
  KEY `ix_workspaces_project_id` (`project_id`),
  CONSTRAINT `workspaces_ibfk_1` FOREIGN KEY (`project_id`) REFERENCES `projects` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
