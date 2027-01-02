export type DeployImpactVerdict = 'worse' | 'ok' | 'not_enough_data'

export type DeployImpactReason = 'errors' | 'latency' | 'cpu' | 'memory'

export interface DeployImpactSide {
  from: string
  to: string
  requests: number | null
  error_rate_5xx: number | null
  p95_ms: number | null
  cpu_percent: number | null
  memory_bytes: number | null
}

export interface DeployImpact {
  deploy_id: string
  verdict: DeployImpactVerdict
  reasons: DeployImpactReason[]
  complete: boolean
  window_seconds: number
  before: DeployImpactSide | null
  after: DeployImpactSide | null
  rollback_deploy_id?: string
}

// ref: f5f44ab15d61
