// Wire types for GET /api/v1/apps/{name}/promote/preview and POST
// /api/v1/apps/{name}/promote (internal/api/promote.go). PromotePreviewSide
// mirrors deployCompare.ts's DeployCompareSide shape but always carries
// live desired state, not a stored deploy attempt: there is no
// deploy_id/commit_sha/status/timestamps to show for either side.

import type { EnvironmentResource } from './environment'
import type { DeployCompareField } from './deployCompare'

export interface PromotePreviewSide {
  app_name: string
  image: string
  image_digest?: string
}

export interface PromoteDiff {
  image?: DeployCompareField
  replicas?: DeployCompareField
  resources?: DeployCompareField
  health?: DeployCompareField
  env_added: string[]
  env_removed: string[]
  env_changed: string[]
  secret_keys_added: string[]
  secret_keys_removed: string[]
  untouched: string[]
}

// Present only when a minimum healthy time is configured.
export interface PromoteSoak {
  required_seconds: number
  healthy_seconds: number
  remaining_seconds: number
  healthy: boolean
}

// The image's latest finished scan; absent when it was never scanned.
export interface PromoteVuln {
  scanner?: string
  counts: {
    critical: number
    high: number
    medium: number
    low: number
    unknown: number
  }
  fixable: number
  threshold: string
  blocked: boolean
  held?: boolean
  reason?: string
}

export interface PromotePreviewResource {
  soak?: PromoteSoak
  vulnerabilities?: PromoteVuln
  sbom_url?: string
  source_app: string
  target_app: string
  environment: EnvironmentResource
  from: PromotePreviewSide
  to: PromotePreviewSide
  changes: DeployCompareField[]
  unsnapshotted_fields: string[]
  note: string
  diff?: PromoteDiff
  blockers?: string[]
  needs_confirmation?: boolean
  frozen?: boolean
  freeze_reason?: string
}

export interface AutoPromoteSoak {
  required_seconds: number
  healthy_seconds: number
  remaining_seconds: number
  healthy: boolean
}

export interface AutoPromoteLast {
  at: string
  target_app: string
  result: 'promoted' | 'approval_pending' | 'up_to_date' | 'failed' | 'claimed'
  detail?: string
  approval_id?: string
  approval_status?: string
}

export interface AutoPromoteResource {
  app: string
  enabled: boolean
  target_app?: string
  environment?: string
  needs_approval: boolean
  required_seconds: number
  soak?: AutoPromoteSoak
  waiting?: string
  detail?: string
  last?: AutoPromoteLast
}
