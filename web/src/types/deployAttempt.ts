import type { ContainerExit } from './containerExit'
import type { DeployFailure } from './deployFailure'
import type { VulnCounts } from './supplyChain'

// Wire type for GET /api/v1/apps/{name}/deploy-attempts
// (internal/api/deploy_attempts.go's handleListDeployAttempts,
// deployAttemptResource). A real, row-per-attempt deploy history,
// additional to types/deploy.ts's ReconcileCondition ("current status",
// not history, see that file's own doc comment for why the two are
// deliberately kept separate rather than one endpoint's shape changing
// underneath its existing consumer).
// 'held' is an automatic deploy parked by a freeze window; 'superseded'
// never applied because a newer deploy already had; 'queued' waits behind
// another deploy (see wait_reason); 'canceled' was stopped by an operator
// before it wrote desired state.
export type DeployAttemptStatus =
  | 'running'
  | 'succeeded'
  | 'failed'
  | 'held'
  | 'awaiting_approval'
  | 'superseded'
  | 'queued'
  | 'canceled'
  | 'pending'
  | 'refused'

// Mirrors internal/store.DeployAttemptSource* on the wire: 'webhook' for
// an unattended git-push build, 'manual' for a dashboard-triggered
// git-source build, 'image' for a bare image-tag redeploy/rollback with
// no build step (and so no commit_sha), 'auto_rollback' for an
// unattended rollback triggered by internal/alerting.MaybeAutoRollback
// once a crashloop alert fires (also no commit_sha: it's the same
// image-tag path as 'image', just driven automatically).
export type DeployAttemptSource =
  | 'webhook'
  | 'manual'
  | 'image'
  | 'compose'
  | 'promote'
  | 'clone'
  | 'schedule'
  | 'auto_rollback'
  | 'restart'
  | 'start'
  | 'stop'
  | 'git_push'
  | 'poll'
  | 'upload'
  | 'pr_comment'

/** The offline server a held deploy waits for, and when the wait ends. */
export interface NodeWait {
  node: string
  expires_at: string
}

export interface DeployAttempt {
  /** 'held' is a finished build the app's publish lock kept off the live site. */
  publish_state?: 'held'
  /** A person pinned this deploy, so cleanup keeps it and its image. */
  pinned?: boolean
  id: string
  service_name: string
  image: string
  commit_sha?: string
  source?: DeployAttemptSource
  status: DeployAttemptStatus
  started_at: string
  finished_at?: string
  error?: string
  /** The create-app-from-git wizard's pre-flight detection result for
   *  this build, e.g. "Node.js". Absent when detection was skipped or
   *  found nothing buildable. */
  detected_framework?: string
  /** Push-payload metadata of a git build; absent for image deploys. */
  branch?: string
  commit_message?: string
  author?: string
  /** Content identity: registry digest, or a build's local image ID. */
  image_digest?: string
  /** Immutable address of this deploy while a retained copy exists. */
  deploy_url?: string
  /** How image_digest was obtained, e.g. Resolved or PullFailedUsingCached. */
  digest_reason?: string
  /** URL of this deploy's preview thumbnail, when one was captured. */
  preview_image_url?: string
  /** What the controller last saw running: 'serving' or 'mismatch'. */
  /** True for the one deploy serving the app now; set by the server. */
  live?: boolean
  /** Server classification, e.g. "rollback" for a redeploy of an earlier image. */
  trigger?: string
  rollout_state?: 'serving' | 'mismatch' | 'superseded'
  /** The server's computed deploy outcome; absent on older servers. */
  outcome?:
    | 'in_progress'
    | 'healthy'
    | 'failed'
    | 'canceled'
    | 'superseded'
    | 'blocked'
    | 'refused'
  /** One-line why behind outcome. */
  outcome_reason?: string
  /** Restart count at which a never-serving rollout counts as failed. */
  rollout_crash_loop_restarts?: number
  running_image_id?: string
  sequence?: number
  /** Why the attempt was held, superseded, or allowed through a freeze. */
  reason?: string
  queued_at?: string
  /** 1-based place in the app's queue, set only while queued. */
  queue_position?: number
  /** The attempt this one retried or rebuilt, absent when it is not a rerun. */
  rerun_of?: string
  /** Set when this deploy is an automatic retry of a network or rate limit failure. */
  retry?: DeployAttemptRetry
  /** 1-based position in the rerun chain, computed by the server. */
  chain_position?: number
  /** Why a queued or held deploy waits, e.g. "waiting for #dep_x". */
  wait_reason?: string
  /** Set while a held deploy waits for its offline server to reconnect. */
  waiting_for_node?: NodeWait
  /** The deploy a queued one waits for. */
  blocked_by?: string
  /** The newer queued deploy that replaced this one. */
  superseded_by?: string
  canceled_by?: string
  /** Packages in the deploy's SBOM, absent when none was recorded. */
  sbom_packages?: number
  /** Findings per severity, absent until the deploy was scanned. */
  vuln_counts?: VulnCounts
  /** Why the deploy failed or is held; absent otherwise. */
  failure?: DeployFailure
  /** Single-deploy endpoint only: how the release container stopped. */
  exit?: ContainerExit
  /** Single-deploy endpoint only: attested builder and source commit, unsigned. */
  provenance?: DeployProvenance
}

export interface DeployProvenance {
  builder?: string
  source_uri?: string
  commit?: string
  /** Set only when both the attested and the deployed commit are known. */
  match?: boolean
}

export interface DeployAttemptRetry {
  attempt: number
  max: number
  /** The failure class that caused the retry, e.g. registry_rate_limited. */
  code: string
  /** When the retry starts, present only while it still waits. */
  next_at?: string
}
