// Wire types for internal/api/traces.go.

export interface TraceSummary {
  trace_id: string
  root_name: string
  start_ns: number
  duration_ns: number
  spans: number
  errors: number
}

export interface TraceSpan {
  trace_id: string
  span_id: string
  parent_id?: string
  name: string
  kind: number
  start_ns: number
  duration_ns: number
  status_code: number
  status_message?: string
  attributes?: Record<string, string | number | boolean>
}

export interface Tracing {
  enabled: boolean
  endpoint: string
  header: string
  // Present only in the response that created or rotated the key.
  key?: string
  env?: Record<string, string>
}

// Wire types for internal/api/trace_switch.go.
export interface TraceSwitchVar {
  name: string
  value?: string
  sensitive?: boolean
  state: 'will_add' | 'added' | 'user_set'
}

export interface TraceSwitchIssue {
  code: string
  message: string
}

export interface TraceSwitch {
  app: string
  enabled: boolean
  enabled_at?: string
  runtime: string
  runtime_source: string
  instrumentation: 'automatic' | 'sdk'
  note: string
  endpoint: string
  vars: TraceSwitchVar[]
  blockers: TraceSwitchIssue[]
  warnings: TraceSwitchIssue[]
  needs_confirm: boolean
  pending_redeploy: boolean
  spans?: { arrived: boolean; since: string; last_span_at?: string }
  redeploy?: {
    state: 'started' | 'pending_approval' | 'not_deployed' | 'unchanged'
    deploy_id?: string
    approval_id?: string
  }
  removed?: string[]
  kept?: string[]
}
