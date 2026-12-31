export type QueueDatabaseState =
  | 'ok'
  | 'partial'
  | 'suspended'
  | 'unreachable'
  | 'unreadable'
  | 'no_access'
  | 'external'

export type QueueStatus =
  'paused' | 'no_worker' | 'not_processing' | 'has_failures'

// Every number and "paused" may be null: unknown, never zero or false.
export interface AppQueue {
  name: string
  prefix: string
  waiting: number | null
  active: number | null
  delayed: number | null
  failed: number | null
  waiting_children: number | null
  kept_completed: number | null
  paused: boolean | null
  oldest_waiting_seconds: number | null
  workers: number | null
  status?: QueueStatus
}

export interface QueueDatabase {
  name: string
  engine: string
  state: QueueDatabaseState
  read_at?: string
  next_cursor?: string
  details_hidden?: boolean
  queues: AppQueue[]
}

// A null number is a gap, never zero.
export interface QueueHistoryPoint {
  at: string
  waiting: number | null
  active: number | null
  failed: number | null
  oldest_waiting_seconds: number | null
}

export interface QueueHistory {
  database: string
  queue: string
  prefix: string
  from: string
  to: string
  bucket_seconds: number
  points: QueueHistoryPoint[]
}

export interface FailedJob {
  id: string
  name?: string
  reason?: string
  attempts: number | null
  failed_at?: string
}

export interface QueueFailureList {
  database: string
  queue: string
  prefix: string
  state: QueueDatabaseState
  details_hidden: boolean
  jobs: FailedJob[]
}

// ref: ccae588b2c1b
