// Wire types for cloud node provisioning, GET/POST
// /api/v1/node-providers[/...] and /api/v1/nodes/provision,
// /api/v1/node-provisions[/...] (internal/api/node_provision.go).

export type NodeProviderMethod =
  | 'api_token'
  | 'access_key'
  | 'assume_role'
  | 'ambient'
  | 'workload_identity_federation'
  | 'service_account_json'
  | 'api_key'
  | 'manual'

export type NodeProviderStatus = 'connected' | 'not_connected' | 'test_failed'

export interface NodeProviderAccount {
  id: string
  label: string
  status: string
  auth_method: string
  region?: string
  needs_relogin: boolean
  last_verified_at?: string
  managed: boolean
}

export interface NodeProviderResource {
  provider: string
  has_token: boolean
  // True when the legacy credential or any active cloud account exists.
  connected?: boolean
  accounts?: NodeProviderAccount[]
  status?: NodeProviderStatus
  methods?: NodeProviderMethod[]
  method?: NodeProviderMethod
  // True when the server lists the plugin method: credentials come from the plugin's own form.
  plugin?: boolean
  label?: string
  location?: string
  notes?: string
  connected_by?: string
  connected_at?: string
  last_tested_at?: string
  last_test_ok?: boolean
  last_test_detail?: string
}

export interface NodeProviderTestResult {
  code?: string
  needs?: string
  ok: boolean
  message: string
  tested_at: string
  // Optional, absent on older servers; parse with parseCapabilities.
  capability_matrix?: unknown
}

export interface NodeProviderRegionResource {
  id: string
  name: string
}

export interface NodeProviderSizeResource {
  id: string
  name: string
  vcpus: number
  memory_mb: number
  disk_gb: number
  price_monthly?: string
  currency?: string
}

// The eight states store.NodeProvision's own status column can hold.
// "installing" is defined server-side for a future agent-reported
// signal but never actually emitted today: this control plane can't yet
// tell "still running cloud-init" apart from "waiting to dial in", so a
// running server is always reported as "enrolling" instead. See
// docs/node-provisioning.md.
export type NodeProvisionStatus =
  | 'creating'
  | 'booting'
  | 'installing'
  | 'enrolling'
  | 'ready'
  | 'failed'
  | 'destroying'
  | 'destroyed'

export type ServerLifecycleState =
  | 'creating'
  | 'enrolling'
  | 'ready'
  | 'offline'
  | 'cordoned'
  | 'draining'
  | 'drained'
  | 'deleting'
  | 'delete_failed'
  | 'failed'
  | 'deleted'

// The one state view of a server (internal/api/node_lifecycle.go). Absent on older servers.
export interface ServerLifecycle {
  state: ServerLifecycleState
  since?: string
  provider_answer?: string
  reason?: string
  next_step?: string
  provision_id?: string
}

export interface NodeProvisionResource {
  id: string
  provider: string
  region: string
  size: string
  name: string
  role: string
  status: NodeProvisionStatus
  ip_address?: string
  node_id?: string
  failure_reason?: string
  lifecycle?: ServerLifecycle
  created_at: string
  updated_at: string
}

export function isTerminalProvisionStatus(
  status: NodeProvisionStatus,
): boolean {
  return (
    status === 'ready' ||
    status === 'failed' ||
    status === 'destroying' ||
    status === 'destroyed'
  )
}
