export interface SmokeCheck {
  path: string
  status: string
  contains?: string
}

export type SmokeOutcome = 'passed' | 'failed' | 'skipped'
export type SmokeState = SmokeOutcome | 'pending' | 'off' | 'none'
export type SmokeOnFailure = 'notify' | 'rollback'

/** Null fields inherit the platform default. */
export interface SmokeChecksRequest {
  enabled: boolean
  checks: SmokeCheck[]
  on_failure: SmokeOnFailure
  attempts: number | null
  timeout: string | null
}

export interface SmokeChecks extends SmokeChecksRequest {
  effective: {
    attempts: number
    timeout: string
    interval: string
    max_checks: number
  }
}

export interface SmokeResult {
  path: string
  expected: string
  outcome: SmokeOutcome
  code?: number
  error?: string
  latency_ms: number
}

export interface SmokeRun {
  trigger: 'auto' | 'manual'
  status: SmokeOutcome
  attempts: number
  message: string
  results: SmokeResult[]
  finished_at: string
}

export interface DeploySmoke {
  deploy_id: string
  state: SmokeState
  runs: SmokeRun[]
}

export interface SmokeManualRun {
  deploy_id?: string
  run: SmokeRun
}
