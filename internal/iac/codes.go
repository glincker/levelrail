package iac

// Codes are frozen: a released code is never renamed or reused, only added to.
// Clients, docs and the API error envelope key off these strings.

// Plan item codes, set on Change.Code when an item cannot be planned.
const (
	// CodeItemFailed means the item failed and no more specific code applies.
	CodeItemFailed = "item_failed"
	// CodePermissionDenied means the token may not read or write the resource.
	CodePermissionDenied = "permission_denied"
	// CodeUnavailable means the control plane does not serve this resource.
	CodeUnavailable = "unavailable"
	// CodeReadFailed means the live state could not be read.
	CodeReadFailed = "read_failed"
	// CodeProtectedResource means the resource is protected from this change.
	CodeProtectedResource = "protected_resource"
	// CodeImmutableField means a declared field cannot change in place.
	CodeImmutableField = "immutable_field"
	// CodeSyncedExternally means the resource is owned by an outside source.
	CodeSyncedExternally = "synced_externally"
)

// Reference codes, for a declared resource that points at one that is absent.
const (
	// CodeRefProjectMissing means a declared resource names a project that does not exist.
	CodeRefProjectMissing = "ref_project_missing"
	// CodeRefEnvironmentMissing means a declared resource names an environment that does not exist.
	CodeRefEnvironmentMissing = "ref_environment_missing"
	// CodeRefAppMissing means a declared resource names an app that does not exist.
	CodeRefAppMissing = "ref_app_missing"
	// CodeRefSecretMissing means a declared resource names a secret that does not exist.
	CodeRefSecretMissing = "ref_secret_missing"
	// CodeRegistryCredentialNotFound means an App names a registry credential the control plane does not have.
	CodeRegistryCredentialNotFound = "registry_credential_not_found" //nolint:gosec // error code name, not a credential
)

// Document and request codes, set outside planning (schema, stacks, apply).
const (
	// CodeSchemaUnknownField means the document uses a field the schema does not define.
	CodeSchemaUnknownField = "schema_unknown_field"
	// CodeSchemaVersionUnsupported means the document declares a schema version this server does not support.
	CodeSchemaVersionUnsupported = "schema_version_unsupported"
	// CodeOwnershipConflict means another stack or a manual change already owns the resource.
	CodeOwnershipConflict = "ownership_conflict"
	// CodePlanStale means the live state changed after the plan was made, so the plan no longer applies.
	CodePlanStale = "plan_stale"
	// CodePlanHashVersion means the saved plan was made with a plan format this server no longer accepts.
	CodePlanHashVersion = "plan_hash_version"
	// CodeStackLocked means another plan or apply holds the stack lock.
	CodeStackLocked = "stack_locked"
	// CodeStackSourceSync means the stack is synced from a git source and cannot take a direct change.
	CodeStackSourceSync = "stack_source_sync"
	// CodePruneGuard means applying would delete more resources than the prune guard allows.
	CodePruneGuard = "prune_guard"
	// CodeApplyDisabled means applying changes through this API is switched off on this server.
	CodeApplyDisabled = "apply_disabled"
	// CodeInvalidRequest means the request body or parameters are malformed.
	CodeInvalidRequest = "invalid_request"
	// CodeInvalidDocument means a document in the request does not parse or validate.
	CodeInvalidDocument = "invalid_document"
	// CodeInvalidName means a resource name breaks the rule the API enforces at creation.
	CodeInvalidName = "invalid_name"
	// CodeCronScheduleInvalid means a CronJob schedule is not a valid cron expression.
	CodeCronScheduleInvalid = "cron_schedule_invalid"
	// CodeCronJobInvalid means a CronJob breaks a name, command, timezone or limit rule.
	CodeCronJobInvalid = "cron_job_invalid"
	// CodeCronHTTPInvalid means the http request of a CronJob breaks a path, method, header or exclusivity rule.
	CodeCronHTTPInvalid = "cron_http_invalid"
	// CodeAlertRuleInvalid means an AlertRule lacks the fields its type needs.
	CodeAlertRuleInvalid = "alert_rule_invalid"
	// CodeDNSNameInvalid means an App dns name breaks the label, wildcard or limit rules.
	CodeDNSNameInvalid = "dns_name_invalid"
	// CodeDNSNameReserved means an App claims a reserved internal name.
	CodeDNSNameReserved = "dns_name_reserved"
	// CodeDNSNameConflict means an App claims a name another app already owns.
	CodeDNSNameConflict = "dns_name_conflict"
)

// Compose reference codes (ADR 081).
const (
	// CodeComposePathInvalid means spec.compose.path is not a clean relative path.
	CodeComposePathInvalid = "compose_path_invalid"
	// CodeComposeRefMissing means a referenced compose file was not sent with the request.
	CodeComposeRefMissing = "compose_ref_missing"
	// CodeComposeTooLarge means a compose file or the attachment total is over its cap.
	CodeComposeTooLarge = "compose_too_large"
	// CodeComposeTooManyFiles means the request holds more compose files than the cap.
	CodeComposeTooManyFiles = "compose_too_many_files"
	// CodeComposeModeConflict means an App sets both spec.compose and spec.service.
	CodeComposeModeConflict = "compose_mode_conflict"
	// CodeComposeUnsupportedKey means a compose file uses a key strict mode refuses, such as build or env_file.
	CodeComposeUnsupportedKey = "compose_unsupported_key"
	// CodeComposeRejected means a compose file breaks a strict guard rule, such as privileged or a host bind.
	CodeComposeRejected = "compose_rejected"
	// CodeComposeSecretLiteral means a compose file holds what looks like a literal secret.
	CodeComposeSecretLiteral = "compose_secret_literal"
	// CodeComposeVarMissing means a compose ${VAR} is not declared in spec.compose.env.
	CodeComposeVarMissing = "compose_var_missing"
	// CodeComposeNoDeployUnsupported means no_deploy was asked for a compose App, which deploys on save.
	CodeComposeNoDeployUnsupported = "compose_no_deploy_unsupported"
	// CodeComposeApplyFailed means a step after a compose deploy failed; a first deploy is removed again.
	CodeComposeApplyFailed = "compose_apply_failed"
)

// Async cloud plan job and approval race codes.
const (
	// CodeApprovalPending means a cloud plan would replace the saved engine plan of a pending approval.
	CodeApprovalPending = "approval_pending"
	// CodePlanSuperseded means a later plan replaced the saved engine plan an approval named.
	CodePlanSuperseded = "plan_superseded"
	// CodeInterrupted means the control plane stopped while the plan job ran.
	CodeInterrupted = "interrupted"
	// CodePlanJobNotFound means no plan job has this id for the stack, or it was pruned.
	CodePlanJobNotFound = "plan_job_not_found"
	// CodePlanTimeout means the plan job ran past cloud.engine_timeout_seconds.
	CodePlanTimeout = "plan_timeout"
)

// Git sync codes. They never carry repository content or credentials.
const (
	// CodeSyncRepoUnreachable means the sync repository could not be fetched.
	CodeSyncRepoUnreachable = "sync_repo_unreachable"
	// CodeSyncPathInvalid means the sync path leaves the checkout or holds a symlink.
	CodeSyncPathInvalid = "sync_path_invalid"
	// CodeSyncLimitsExceeded means the repository or its files passed a sync limit.
	CodeSyncLimitsExceeded = "sync_limits_exceeded"
	// CodeSyncPlanFailed means the synced documents could not be planned.
	CodeSyncPlanFailed = "sync_plan_failed"
	// CodeSyncSecretInRepo means a synced document holds a literal secret value.
	CodeSyncSecretInRepo = "sync_secret_in_repo"
	// CodeSyncDiskLow means free disk was below stacks.sync_min_free_mb, so nothing was fetched.
	CodeSyncDiskLow = "sync_disk_low"
	// CodeSyncApplyFailed means a sync apply was refused or failed; the stack is unchanged.
	CodeSyncApplyFailed = "sync_apply_failed"
)

// CodeEnvironmentProtected means an App would be bound into a protected environment, which IaC cannot confirm.
const CodeEnvironmentProtected = "environment_protected"

// Repository codes of an App with spec.source.
const (
	// CodeGitConnectionNotFound means an App names a git connection that does not exist or is not unique.
	CodeGitConnectionNotFound = "git_connection_not_found"
	// CodeGitSourceRefused means the declared repository cannot replace or use the live connection.
	CodeGitSourceRefused = "git_source_refused"
)

// AllCodes lists every frozen code, for docs and guard tests.
var AllCodes = []string{
	CodeItemFailed, CodePermissionDenied, CodeUnavailable, CodeReadFailed,
	CodeProtectedResource, CodeImmutableField, CodeSyncedExternally,
	CodeRefProjectMissing, CodeRefEnvironmentMissing, CodeRefAppMissing, CodeRefSecretMissing,
	CodeSchemaUnknownField, CodeSchemaVersionUnsupported, CodeOwnershipConflict,
	CodePlanStale, CodePlanHashVersion, CodeStackLocked, CodeStackSourceSync, CodePruneGuard, CodeApplyDisabled,
	CodeInvalidRequest, CodeInvalidDocument, CodeInvalidName,
	CodeCronScheduleInvalid, CodeCronJobInvalid, CodeCronHTTPInvalid, CodeAlertRuleInvalid,
	CodeDNSNameInvalid, CodeDNSNameReserved, CodeDNSNameConflict,
	CodeApprovalPending, CodePlanSuperseded, CodeInterrupted, CodePlanJobNotFound, CodePlanTimeout,
	CodeSyncRepoUnreachable, CodeSyncPathInvalid, CodeSyncLimitsExceeded, CodeSyncPlanFailed,
	CodeComposePathInvalid, CodeComposeRefMissing, CodeComposeTooLarge, CodeComposeTooManyFiles,
	CodeComposeModeConflict, CodeComposeUnsupportedKey, CodeComposeRejected, CodeComposeSecretLiteral,
	CodeComposeVarMissing, CodeComposeNoDeployUnsupported, CodeComposeApplyFailed,
	CodeSyncSecretInRepo, CodeSyncDiskLow, CodeSyncApplyFailed, CodeEnvironmentProtected,
	CodeRegistryCredentialNotFound, CodeGitConnectionNotFound, CodeGitSourceRefused,
}
