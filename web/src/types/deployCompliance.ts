import type {
  PolicyMode,
  PolicyRuleId,
  PolicyRules,
} from '../queries/deployPolicies'

export type PolicyPresetId = 'start_safe' | 'production' | 'strict'

export interface PolicyPreset {
  id: PolicyPresetId
  rules: PolicyRules
}

export type FixKind =
  'limits' | 'read_only_root' | 'egress_allowlist' | 'pin_digest' | 'readiness'

export interface FindingFix {
  kind: FixKind
  automatic: boolean
  restarts: boolean
  unavailable_reason?: string
}

export interface PolicyException {
  id: string | number
  reason: string
  created_by: string
  expires_at: string
}

export interface Finding {
  rule: PolicyRuleId
  code: string
  mode: PolicyMode | 'unknown'
  message: string
  next_action: string
  fix?: FindingFix | null
  exception?: PolicyException | null
}

export interface ComplianceApp {
  app: string
  project_id?: string
  environment_id?: string
  findings?: Finding[] | null
}

export interface Compliance {
  checked: number
  failing: number
  warning: number
  excepted: number
  /** Rules that are on. Absent means unknown, never zero. */
  rules_on?: number
  exception_max_days?: number
  apps: ComplianceApp[]
}

export interface FixResult {
  app: string
  code: string
  kind: FixKind
  changes?: { field: string; from: string; to: string }[] | null
  restarts: boolean
  applied: boolean
  deploy_id?: string
  plan_hash?: string
}

// ref: 55c1eee946ca
