// Per-node SSH guard state (internal/api/ssh_guard.go).

export interface SSHGuardBlock {
  ip: string
  remaining_seconds: number
}

export interface SSHGuard {
  node_id: string
  enabled: boolean
  supported: boolean
  reason?: string
  blocks: SSHGuardBlock[]
  allowlist: string[]
  max_failures: number
  window_seconds: number
  block_seconds: number
  max_blocks: number
}

// ref: efdbad9ee4f2
