export type SlowRoutesState =
  'ok' | 'too_few_requests' | 'waiting' | 'none' | 'unavailable'

export interface SlowRoute {
  route: string
  before_requests: number
  after_requests: number
  before_avg_ms: number
  after_avg_ms: number
  slower_percent: number
}

export interface SlowRoutes {
  deploy_id: string
  state: SlowRoutesState
  before_from: string | null
  before_to: string | null
  after_from: string | null
  after_to: string | null
  min_requests: number
  compared: number
  too_few: number
  routes: SlowRoute[]
}

export interface ContractSide {
  deploy_id: string
  state: 'found' | 'no_document' | 'unreachable' | 'none'
  message?: string
  source?: string
  captured_at: string | null
  operations: number
}

export type ApiChangeKind =
  | 'endpoint_removed'
  | 'endpoint_added'
  | 'required_added'
  | 'required_removed'
  | 'response_removed'
  | 'response_added'

export interface ApiChange {
  kind: ApiChangeKind
  method: string
  path: string
  detail?: string
  breaking: boolean
}

export interface ApiChanges {
  state: 'compared' | 'none'
  from: ContractSide | null
  to: ContractSide | null
  breaking: number
  changes: ApiChange[]
  truncated: boolean
}

export interface PageCheckReport {
  state: 'checked' | 'not_html' | 'unreachable' | 'none'
  message?: string
  status: number
  https_page: boolean
  insecure: { kind: string; url: string }[] | null
  insecure_count: number
  html_bytes: number
  total_bytes: number
  assets:
    | {
        kind: 'image' | 'script' | 'stylesheet'
        path: string
        bytes: number
        measured: boolean
        truncated?: boolean
      }[]
    | null
  external_not_measured: number
  skipped: number
  truncated: boolean
}

export interface PageCheck {
  deploy_id: string
  state: PageCheckReport['state']
  checked_at: string | null
  page: PageCheckReport | null
}

// ref: 7fde3feae4e7
