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

/** One editable init step or sidecar; env values are write only. */
export interface AppHelperSpec {
  name: string
  image?: string
  command?: string[]
  timeout?: string
  env?: Record<string, string>
  keep_env?: string[]
  env_keys?: string[]
}

export interface AppHelpersConfig {
  init: AppHelperSpec[]
  sidecars: AppHelperSpec[]
}

// ref: 10036250dca1
