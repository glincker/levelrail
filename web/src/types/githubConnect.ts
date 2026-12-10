// Wire types for the shared GitHub App sign in (internal/api/github_device.go).

import type { GitProviderConnection } from './gitConnections'

export interface GitHubConnectStatus {
  /** False while no shared client ID is set. */
  available: boolean
  install_url?: string
  connections: GitProviderConnection[]
}

export interface GitHubConnectFlow {
  flow_id: string
  user_code: string
  verification_uri: string
  expires_in: number
  interval: number
}

export interface GitHubConnectPoll {
  status: 'pending' | 'connected' | 'expired' | 'denied'
  interval?: number
}

// ref: 6cd02717b5e9
