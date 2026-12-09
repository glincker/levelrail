// Mirrors internal/api's appHelperResource.
export type AppHelperState =
  | 'running'
  | 'exited'
  | 'succeeded'
  | 'failed'
  | 'not_run'
  | 'missing'
  | 'unknown'

export interface AppHelper {
  kind: 'init' | 'sidecar'
  name: string
  image?: string
  replica: number
  state: AppHelperState
  exit_code?: number
  oom_killed?: boolean
  restart_count?: number
}

// ref: 10036250dca1
