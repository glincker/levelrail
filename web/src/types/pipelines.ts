// Wire types for the CI/CD pipeline resources, matching
// internal/api/pipelines.go's resource structs exactly (snake_case JSON).

export type PipelineStatus =
  | 'queued'
  | 'pending'
  | 'running'
  | 'waiting_approval'
  | 'succeeded'
  | 'failed'
  | 'cancelled'
  | 'skipped'

export type PipelineTrigger =
  | 'push'
  | 'pull_request'
  | 'merge_group'
  | 'tag'
  | 'manual'
  | 'schedule'
  | 'api'
  | 'webhook'
  | 'pipeline'
  | 'alert'
  | 'cert_renewed'

export interface PipelineRunBrief {
  id: string
  number: number
  status: PipelineStatus
}

export interface Pipeline {
  id: string
  app: string
  // scope and project say who owns it; app is empty outside the app scope.
  scope?: 'app' | 'project' | 'instance'
  project?: string
  name: string
  source: string
  enabled: boolean
  yaml?: string
  triggers?: PipelineTrigger[]
  parameters?: PipelineParameter[]
  jobs: number
  pr_secrets?: 'none'
  last_run?: PipelineRunBrief
  next_run_at?: string
  created_at: string
  updated_at: string
  source_sha?: string
  diverged?: boolean
}

export interface PipelineStep {
  index: number
  name: string
  kind: string
  status: PipelineStatus
  reason?: string
  exit_code?: number
  finally?: boolean
  attempt: number
  started_at?: string
  finished_at?: string
}

export interface PipelineJob {
  key: string
  name: string
  stage?: string
  needs: string[]
  matrix?: Record<string, string>
  node_id?: string
  status: PipelineStatus
  reason?: string
  attempt: number
  outputs?: Record<string, string>
  started_at?: string
  finished_at?: string
  steps: PipelineStep[]
  test_report?: PipelineTestReport
}

export interface PipelineTestFailure {
  suite?: string
  class?: string
  name: string
  kind: 'failure' | 'error'
  message?: string
  detail?: string
}

export interface PipelineCoverage {
  format: string
  lines_covered: number
  lines_total: number
  branches_covered?: number
  branches_total?: number
  percent: number
}

export interface PipelineTestReport {
  files: number
  total: number
  failed: number
  errored: number
  skipped: number
  duration_ms: number
  truncated?: boolean
  failures?: PipelineTestFailure[]
  warnings?: string[]
  coverage?: PipelineCoverage
  muted?: string[]
}

export interface PipelineApproval {
  id: number
  job: string
  step_index: number
  message: string
  required_ability: string
  decision?: 'approved' | 'rejected'
  decided_by?: string
  comment?: string
  expires_at?: string
  created_at: string
  decided_at?: string
}

export interface PipelineRun {
  id: string
  pipeline_id: string
  pipeline_name: string
  app: string
  // Set for project and instance runs, whose app is empty.
  scope?: 'app' | 'project' | 'instance'
  project?: string
  number: number
  trigger: PipelineTrigger
  actor?: string
  ref?: string
  commit_sha?: string
  inputs?: Record<string, string>
  rerun_note?: string
  payload_bytes?: number
  payload_type?: string
  upstream?: { run_id: string; pipeline: string }
  alert?: { rule: string; severity: string; app?: string }
  status: PipelineStatus
  reason?: string
  created_at: string
  started_at?: string
  finished_at?: string
  jobs?: PipelineJob[]
  approvals?: PipelineApproval[]
  hold?: PipelineHold
  report?: PipelineRunReport
  isolation?: 'restricted' | 'fork'
  pr_number?: number
  compute_seconds?: number
  // cost_micros is the estimate in millionths, absent when no rate is set.
  cost_micros?: number
  // view is the additive shared run model: stages with node and cache info.
  view?: PipelineRunView
  // Only on the single read of a failed or cancelled run.
  rerun?: PipelineRerunEffects
}

// PipelineRerunEffects says what repeating a run can change.
export interface PipelineRerunEffects {
  // false when something could not be read: the rest may be incomplete.
  known: boolean
  targets?: string[]
  // Apps the caller may not see.
  hidden_targets?: number
  // Pipelines the result of the run starts.
  starts?: string[]
  newer_deployment?: boolean
}

export type PipelineCacheState = 'hit' | 'partial' | 'miss' | 'unknown'

export interface PipelineCacheInfo {
  state: PipelineCacheState
  key?: string
  miss_step?: string
  miss_cause?: string
  vertices?: number
  cached?: number
}

export interface PipelineStageNode {
  id: string
  why?: string
}

export interface PipelineStageView {
  key: string
  name: string
  stage?: string
  status: string
  reason?: string
  cache: PipelineCacheInfo
  node?: PipelineStageNode
}

export interface PipelineRunView {
  stages: PipelineStageView[]
}

export interface PipelineStepCacheEntry {
  family: string
  key: string
  size_bytes: number
  updated_at: string
}

export interface PipelineStepCache {
  app: string
  entries: PipelineStepCacheEntry[]
  total_bytes: number
}

export interface PipelineStepCacheCleared {
  app: string
  removed: number
  freed_bytes: number
}

// PipelineRunReport is the run's commit status as posted to the git forge.
// url is the forge's page for the commit; warning says why a post failed
// (a failed post never fails the run).
export interface PipelineRunReport {
  provider?: string
  state?: string
  url?: string
  warning?: string
}

export interface PipelineFilters {
  paths: string[]
  paths_ignore: string[]
  report_status: boolean
  // split is true when push and pull_request carry different filters; the
  // editor then leaves both untouched and only edits report_status.
  split: boolean
}

export interface PipelineFiltersRequest {
  yaml: string
  paths?: string[]
  paths_ignore?: string[]
  report_status?: boolean
}

export interface PipelineHold {
  state: 'pending' | 'approved' | 'rejected'
  reason: string
  by?: string
  at?: string
}

export interface PipelineSyncStatus {
  connected: boolean
  repo_is_truth: boolean
  last_sha?: string
  last_synced_at?: string
  last_error?: string
}

export type PipelineSyncOutcome =
  'created' | 'updated' | 'unchanged' | 'diverged' | 'invalid' | 'refused'

export interface PipelineSyncItem {
  file: string
  name: string
  outcome: PipelineSyncOutcome
  message?: string
}

export interface PipelineSyncResult {
  sha: string
  dir?: string
  items: PipelineSyncItem[]
}

export interface PipelineTriggerDecision {
  id: number
  pipeline?: string
  event: string
  ref?: string
  sha?: string
  decision: 'started' | 'held' | 'skipped' | 'failed'
  reason: string
  run_id?: string
  created_at: string
}

export interface PipelineIssue {
  path: string
  line: number
  message: string
}

export interface PipelineValidation {
  valid: boolean
  issues: PipelineIssue[]
  triggers?: PipelineTrigger[]
  jobs?: number
  filters?: PipelineFilters
}

export interface PipelineSaveRequest {
  name?: string
  yaml: string
  enabled?: boolean
}

export interface PipelineStartRequest {
  ref?: string
  sha?: string
  inputs?: Record<string, string>
}

export interface PipelineLogLine {
  id: number
  job: string
  step: number
  stream: 'stdout' | 'stderr'
  line: string
  time: string
}

export type PipelineParameterType = 'string' | 'choice' | 'boolean'

export interface PipelineParameter {
  name: string
  type?: PipelineParameterType
  default?: string
  choices?: string[]
  required?: boolean
  description?: string
}

export interface PipelineArtifact {
  id: string
  job: string
  name: string
  size_bytes: number
  sha256: string
  created_at: string
  expires_at: string
}

export interface PipelineWebhook {
  configured: boolean
  enabled?: boolean
  hmac?: boolean
  path?: string
  created_at?: string
  rotated_at?: string
  last_used_at?: string
  // token and secret are present only on the response that minted them.
  token?: string
  secret?: string
}

export interface PipelineWebhookRequest {
  hmac?: boolean
  enabled?: boolean
}

export type PipelineWebhookOutcome =
  'received' | 'started' | 'rejected' | 'failed' | 'skipped'

export interface PipelineWebhookDelivery {
  id: string
  received_at: string
  status_code: number
  outcome: PipelineWebhookOutcome
  reason?: string
  run_id?: string
  idempotency_key?: string
  content_type?: string
  body_bytes: number
  replayable: boolean
}

export interface PipelineGraphNode {
  key: string
  name: string
  stage?: string
  depth: number
  needs: string[]
  steps: string[]
  /** Steps as written in the file, the indexes edit operations use. */
  source_steps?: string[]
  /** Server id the job names; empty with no labels means automatic. */
  node?: string
  /** Node labels the job requires, as key or key=value. */
  runs_on?: string[]
  /** Names of the job's service containers. */
  services?: string[]
}

export type PipelineEditOp =
  | { op: 'add_job'; job: string; stage?: string }
  | { op: 'remove_job'; job: string }
  | { op: 'rename_job'; job: string; to: string }
  | { op: 'add_need' | 'remove_need'; job: string; need: string }
  | { op: 'set_stage'; job: string; stage: string }
  | { op: 'set_placement'; job: string; node?: string; runs_on?: string[] }
  | {
      op: 'add_step'
      job: string
      run?: string
      uses?: string
      with?: Record<string, string>
    }
  | { op: 'remove_step'; job: string; index: number }
  | { op: 'move_step'; job: string; index: number; dest: number }

export interface PipelineEditResult {
  yaml: string
  graph: PipelineDefinitionGraphData
}

export interface PipelineDefinitionGraphData {
  stages: string[]
  nodes: PipelineGraphNode[]
}
