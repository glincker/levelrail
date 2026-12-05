// Wire types for the failed deploy repair sessions (internal/api/repair.go).
export type RepairStatus =
  | 'open'
  | 'applying'
  | 'awaiting_approval'
  | 'verifying'
  | 'fixed'
  | 'exhausted'
  | 'closed'

export interface RepairChange {
  field: string
  from?: string
  to?: string
  needs_input?: boolean
  from_hidden?: boolean
}

export interface RepairProposal {
  n: number
  code: string
  title: string
  label: string
  kind: 'env' | 'config' | 'redeploy' | 'manual'
  explanation?: string
  hint?: string
  appliable: boolean
  changes: RepairChange[]
}

export interface RepairAttempt {
  n: number
  label: string
  deploy_id?: string
  outcome: 'pending' | 'fixed' | 'still_failing' | 'blocked' | 'unverified'
  detail?: string
}

export interface RepairSession {
  id: string
  app: string
  failed_deploy_id: string
  current_deploy_id: string
  status: RepairStatus
  rev: number
  detail?: string
  max_attempts: number
  proposals: RepairProposal[]
  attempts: RepairAttempt[]
  prior_attempts?: number
}

export interface RepairApproval {
  proposal: number
  rev: number
  inputs: Record<string, string>
  confirm: boolean
  override_freeze: boolean
  override_reason: string
}

// ref: a61684377809
