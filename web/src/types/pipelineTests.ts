// Wire types for per test history, matching internal/api/pipelines_test_history.go.

export type PipelineTestFilterKind = 'all' | 'flaky' | 'new_failures'

export interface PipelineTestSummary {
  id: number
  job: string
  suite?: string
  class?: string
  name: string
  runs: number
  passed: number
  failed: number
  skipped: number
  last_status: string
  last_run_id: string
  last_run_number: number
  last_run_at: string
  avg_duration_ms: number
  flips: number
  flaky: boolean
  flaky_reason?: string
  newly_failing: boolean
  last_pass_run_number?: number
  last_pass_commit_sha?: string
  mute?: PipelineTestMute
}

export interface PipelineTestMute {
  id: number
  job: string
  suite?: string
  class?: string
  name: string
  reason: string
  created_by: string
  created_at: string
  expires_at: string
}

export interface PipelineTestPage {
  latest_run?: { id: string; number: number; ref: string; commit_sha: string }
  total: number
  limit: number
  offset: number
  tests: PipelineTestSummary[]
  truncated?: boolean
  mutes: PipelineTestMute[]
  mute_max_days: number
}

export interface PipelineTestResult {
  run_id: string
  run_number: number
  ref: string
  commit_sha: string
  status: string
  mixed?: boolean
  duration_ms: number
  at: string
}

export interface PipelineTestDetail {
  test: PipelineTestSummary
  total: number
  limit: number
  offset: number
  results: PipelineTestResult[]
  truncated?: boolean
}

// ref: c80de5336369
