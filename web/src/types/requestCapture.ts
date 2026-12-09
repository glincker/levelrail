// Shapes of GET/POST/DELETE /api/v1/apps/{name}/request-capture (internal/reqinspect).

export interface CaptureStatus {
  active: boolean
  started_at?: string
  expires_at?: string
  requests: number
  bytes: number
  dropped: number
}

export interface CapturedSummary {
  id: string
  at: string
  method: string
  host: string
  path: string
  query?: string
  status: number
  duration_ms: number
  body_bytes: number
  body_truncated: boolean
  upgrade?: boolean
  replayed?: boolean
  replayable: boolean
}

export interface RequestCapture {
  app: string
  capture: CaptureStatus
  requests: CapturedSummary[]
}

export interface CapturedMessage {
  headers: Record<string, string[]>
  body?: string
  body_note?: string
}

export type CapturedDetail = CapturedSummary & CapturedMessage

export interface ReplayResult extends CapturedMessage {
  status: number
  duration_ms: number
  body_truncated: boolean
  omitted_headers?: string[]
}

// ref: 09030ad28bc6
