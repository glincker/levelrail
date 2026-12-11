// Wire types for the network share resource, matching
// internal/api/network_shares.go's networkShareResource /
// createNetworkShareRequest exactly. Password is write-only, present on
// the create/update request and nowhere else: never echoed back.

export type NetworkShareProtocol = 'nfs' | 'cifs'

export type DiscoveredService =
  'smb' | 'nfs' | 'ssh' | 'docker-api' | 'docker-tls'

export interface DiscoveredHost {
  ip: string
  name?: string
  vendor?: string
  services: DiscoveredService[]
}

export interface DiscoverResult {
  subnets: string[]
  limited_reason?: 'container_network' | 'no_private_network'
  message?: string
  hosts: DiscoveredHost[]
  truncated?: boolean
  incomplete?: boolean
}

export interface NetworkShare {
  id: string
  name: string
  protocol: NetworkShareProtocol
  host: string
  remote_path: string
  mount_options?: string
  username?: string
  created_at: string
}

export interface CreateNetworkShareRequest {
  name: string
  protocol: NetworkShareProtocol
  host: string
  remote_path: string
  mount_options?: string
  username?: string
  password?: string
}

export interface UpdateNetworkShareRequest {
  name: string
  protocol: NetworkShareProtocol
  host: string
  remote_path: string
  mount_options?: string
  username?: string
  password?: string
}
