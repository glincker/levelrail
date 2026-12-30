import type { DeployFailure } from './deployFailure'
import type { VulnCounts } from './supplyChain'

export const DEPLOYMENT_STATUSES = [
  'building',
  'queued',
  'ready',
  'failed',
  'canceled',
  'held',
  'awaiting_approval',
  'rolled_back',
  'superseded',
  'refused',
] as const

export type DeploymentStatus = (typeof DEPLOYMENT_STATUSES)[number]

export const DEPLOYMENT_TRIGGERS = [
  'git push',
  'manual',
  'rollback',
  'api',
  'preview',
  'schedule',
  'restart',
  'pipeline',
] as const

export interface DeploymentSteps {
  done: number
  running: number
  failed: number
  failing_step?: string
  /** Named steps of a static build: cloning, building, publishing, live. */
  items?: DeploymentStep[]
  total?: number
}

export interface DeploymentStep {
  name: string
  state: 'pending' | 'running' | 'done' | 'failed' | 'unknown'
}

/** Wire shape of one row from GET /api/v1/deployments. */
export interface Deployment {
  /** True for the first attempt the app ever had, so it is not a redeploy. */
  first_deploy?: boolean
  id: string
  app: string
  status: DeploymentStatus
  trigger: string
  environment: string
  image: string
  image_ref: string
  image_digest: string
  digest_reason: string
  rollout_state: string
  commit_sha: string
  /** Empty when the repository host is not a known forge. */
  commit_url?: string
  branch: string
  commit_message: string
  author: string
  pr_number: number | null
  started_at: string
  finished_at: string | null
  duration_ms: number | null
  steps: DeploymentSteps | null
  error_summary: string | null
  /** Classified cause, absent when the deploy neither failed nor is blocked. */
  failure?: DeployFailure
  reason_code: string
  reason: string
  rollback_of: string | null
  rolled_back_by: string | null
  superseded_by: string | null
  is_live: boolean
  /** Operator note on this deploy, absent when there is none. */
  note?: string
  approval_id: string | null
  queued_at: string | null
  /** 1-based place in the app's deploy queue, null once it left the queue. */
  queue_position: number | null
  wait_reason: string | null
  /** Id of the deploy this one is queued behind. */
  blocked_by: string | null
  canceled_by: string | null
  preview_image_url: string | null
  /** Packages in the deploy's SBOM, null when none was recorded. */
  sbom_packages: number | null
  /** Findings per severity, null until the deploy was scanned. */
  vuln_counts: VulnCounts | null
}

export interface DeploymentListPage {
  items: Deployment[]
  next_cursor: string
}

export interface DeploymentDay {
  date: string
  total: number
  succeeded: number
  failed: number
}

export interface DeploymentsSummary {
  window: string
  counts: Record<string, number>
  in_progress: number
  needs_attention: number
  failure_rate_24h: number | null
  duration: {
    median_ms: number | null
    p95_ms: number | null
    samples: number
  }
  per_day: DeploymentDay[]
}

export type DeploymentEventType = 'created' | 'step' | 'finished'

export interface DeploymentEvent {
  type: DeploymentEventType
  step?: { name: string; status: string }
  deployment: Deployment
}
