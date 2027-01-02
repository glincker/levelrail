// Response of GET /api/v1/apps/{name}/networks.
export type DeclaredNetworkStatus =
  'applied' | 'pending' | 'blocked' | 'unknown'

export interface DeclaredNetworkAttachment {
  container: string
  ip: string
  aliases: string[] | null
  detached?: boolean
}

export interface DeclaredNetwork {
  name: string
  docker_name: string
  subnet?: string
  gateway?: string
  ipv4_address?: string
  aliases: string[]
  status: DeclaredNetworkStatus
  attachments: DeclaredNetworkAttachment[]
}

export interface DeclaredNetworks {
  networks: DeclaredNetwork[]
  blocked_reason?: string
}

// ref: 4fe96a75e7da
