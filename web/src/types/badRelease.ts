// Shape of GET /api/v1/apps/{name}/bad-release (internal/badrelease).

export type ReleaseVerdict = 'good' | 'worse' | 'not_enough_data'

export type BadReleaseStatus =
  'found' | 'recovered' | 'none_worse' | 'not_enough_data'

export interface ReleaseCount {
  count: number
  hours: number
  per_hour: number
}

export interface ReleaseSignals {
  restarts: ReleaseCount | null
  new_error_groups: ReleaseCount | null
  traffic: {
    requests: number
    error_rate_5xx: number
    p95_ms: number
  } | null
  crash_loop: boolean
  oom_killed: boolean
  unhealthy?: string
  failed_deploys: number
}

export interface JudgedRelease {
  deploy_id: string
  image: string
  commit_sha?: string
  from: string
  to: string
  live: boolean
  window_seconds: number
  signals: ReleaseSignals
  verdict: ReleaseVerdict
  why: string[] | null
}

export interface BadReleaseReport {
  app: string
  status: BadReleaseStatus
  summary: string
  first_bad_deploy_id?: string
  rollback_candidate?: {
    deploy_id: string
    image: string
    commit_sha?: string
  }
  releases: JudgedRelease[]
  notes: string[] | null
}

// ref: b802b5dada5d
