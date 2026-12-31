export interface MonitorStatusRange {
  min: number
  max: number
}

export type MonitorKind =
  'http' | 'tcp' | 'heartbeat' | 'tls' | 'dns' | 'ping' | 'api' | 'websocket'

export type MonitorStepMethod =
  'GET' | 'HEAD' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'

export interface MonitorJsonCheck {
  path: string
  equals?: string
}

// An omitted equals only requires presence; "" means equal to empty.
export interface MonitorHeaderCheck {
  name: string
  equals?: string
}

export interface MonitorCapture {
  name: string
  from: 'json' | 'header' | 'cookie'
  key: string
}

interface MonitorStepBase {
  name: string
  method?: MonitorStepMethod
  url: string
  expect?: MonitorStatusRange[]
  contains?: string
  json?: MonitorJsonCheck[]
  capture?: MonitorCapture[]
}

// headers and body are write only; reads report header_names and has_body.
export interface MonitorStepInput extends MonitorStepBase {
  headers?: Record<string, string>
  body?: string
}

export interface MonitorStep extends MonitorStepBase {
  header_names?: string[]
  has_body?: boolean
}

export interface Monitor {
  id: string
  name: string
  kind: MonitorKind
  interval_seconds: number
  timeout_ms: number
  enabled: boolean
  url?: string
  steps?: MonitorStep[]
  method?: string
  header_names?: string[]
  json?: MonitorJsonCheck[]
  response_headers?: MonitorHeaderCheck[]
  expect?: MonitorStatusRange[]
  contains?: string
  follow_redirects?: boolean
  host?: string
  port?: number
  grace_seconds?: number
  sdk_check_ins?: boolean
  warn_days?: number
  crit_days?: number
  // Secret ping path, returned once by create.
  ping_path?: string
  created_at: string
  status_link?: boolean
  link_confirm_failures?: number
  link_recovery_seconds?: number
  node_id?: string
  locations?: string[]
  state?:
    | 'up'
    | 'suspect'
    | 'down'
    | 'recovering'
    | 'degraded'
    | 'unknown'
    | 'app_stopped'
    | 'app_asleep'
  consecutive_failures?: number
  consecutive_successes?: number
}

export interface MonitorResult {
  at: number
  ok: boolean
  latency_ms: number
  code?: number
  reason?: string
}

export interface MonitorRollup {
  bucket: number
  total: number
  failed: number
  avg_latency_ms: number
  max_latency_ms: number
}

export interface MonitorLocationResult {
  at: number
  location: string
  status: 'ok' | 'fail' | 'unsupported' | 'unreachable' | 'refused'
  latency_ms: number
  code?: number
  reason?: string
}

export interface MonitorResults {
  locations?: MonitorLocationResult[]
  monitor_id: string
  raw: MonitorResult[]
  rollup: MonitorRollup[]
}

export interface CreateMonitorInput {
  name: string
  kind: MonitorKind
  interval_seconds: number
  timeout_ms: number
  grace_seconds?: number
  sdk_check_ins?: boolean
  warn_days?: number
  crit_days?: number
  url?: string
  steps?: MonitorStepInput[]
  headers?: Record<string, string>
  json?: MonitorJsonCheck[]
  response_headers?: MonitorHeaderCheck[]
  host?: string
  port?: number
  status_link?: boolean
  locations?: string[]
  // Not edited by the form, carried over when a monitor is duplicated.
  method?: string
  expect?: MonitorStatusRange[]
  contains?: string
  follow_redirects?: boolean
  link_confirm_failures?: number
  link_recovery_seconds?: number
}

// Absent fields keep their stored value; the kind cannot change.
export type UpdateMonitorInput = Partial<Omit<CreateMonitorInput, 'kind'>> & {
  enabled?: boolean
}
