// Wire types for internal/api/errors_issues.go.

export type ErrorStatus = 'open' | 'resolved' | 'ignored'

export interface ErrorIssue {
  fingerprint: string
  title: string
  level: string
  first_seen_ns: number
  last_seen_ns: number
  count: number
  last_release?: string
  last_deploy_id?: string
  status: ErrorStatus
  regressed: boolean
}

export interface ErrorFrame {
  filename?: string
  abs_path?: string
  module?: string
  function?: string
  lineno?: number
  colno?: number
  in_app?: boolean
  // Set when filename, line and column were read from an uploaded source map.
  source_mapped?: boolean
  generated?: {
    filename?: string
    function?: string
    lineno?: number
    colno?: number
  }
}

// Frames are oldest first, as the SDK sends them.
export interface ErrorException {
  type?: string
  value?: string
  frames: ErrorFrame[]
}

// The scrubbed Sentry event as stored; only the parts the UI reads.
export interface ErrorEventDoc {
  message?: string | { formatted?: string; message?: string }
  request?: { url?: string; method?: string }
  tags?: Record<string, string>
}

export interface ErrorEvent {
  event_id: string
  timestamp_ns: number
  release?: string
  environment?: string
  deploy_id?: string
  event?: ErrorEventDoc
  exceptions?: ErrorException[]
  // Minified files of this release that have no uploaded source map.
  missing_source_maps?: string[]
}

export interface ErrorIssueDetail {
  issue: ErrorIssue
  events: ErrorEvent[]
}

export interface ErrorTracking {
  enabled: boolean
  endpoint: string
  // Present only in the response that created or rotated the key.
  dsn?: string
  env?: Record<string, string>
}
