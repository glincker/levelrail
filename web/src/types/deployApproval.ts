import type { CleanupKind, RemovalResult } from '../queries/removalPlan'
import type { PromoteVuln } from './promote'
// Wire types for internal/api's deploy_approvals.go: the two-person
// approval gate a deploy/promote into a protected environment now goes
// through, replacing the old same-actor confirm-flag gate. Field names
// mirror the JSON wire shape directly, the same convention
// types/appDetail.ts's own doc comment establishes for this dashboard.

// approving: one approver holds the claim while the change applies; it
// ends as approved or returns to pending.
export type DeployApprovalStatus =
  'pending' | 'approving' | 'approved' | 'rejected' | 'expired'

export type DeployApprovalAction =
  'deploy' | 'promote' | 'delete_app' | 'restore_app' | 'release_group'

export interface DeployApprovalResource {
  id: string
  service_name: string
  source_service_name?: string
  environment_id: string
  action: DeployApprovalAction
  image: string
  status: DeployApprovalStatus
  requested_by_type: string
  requested_by: string
  requested_by_name: string
  approved_by_type?: string
  approved_by?: string
  approved_by_name?: string
  reason?: string
  created_at: string
  expires_at: string
  decided_at?: string
  // Set when the environment needs more than one distinct approver.
  approvals_required?: number
  approvals_received?: number
  // Set on a held agent action: which agent, and the request a release lets through.
  held_agent_id?: string
  held_method?: string
  held_path?: string
  // Absent on a held action means no state check: later changes are not detected.
  state_digest?: string
  /** That state now, on a pending hold. Approving sends it back. */
  current_state_digest?: string
  // What approving a parked app delete removes besides the app.
  also_removes?: CleanupKind[]
  // Set when the vulnerability gate held a promote for the approvers.
  vulnerabilities?: PromoteVuln
  // Set on a held compose deploy: the file and profiles it runs, and the profiles running now while undecided.
  compose_path?: string
  profiles?: string[]
  deployed_profiles?: string[]
  // The port answers a held compose deploy would apply, one server line each.
  port_choices?: string[]
}

export interface DeployApprovalListResult {
  approvals: DeployApprovalResource[]
}

export interface DeployApprovalDecisionResult {
  approval: DeployApprovalResource
  app: { name: string; image: string }
  // What an approved delete removed or kept outside the app.
  cleanup?: RemovalResult[]
  // Data an approved delete was asked to destroy but could not.
  volumes_kept?: { name: string; node_name?: string; reason: string }[]
  // The app is gone but its containers are still being removed.
  teardown_pending?: boolean
}
