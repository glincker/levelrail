export interface ProviderNodeRef {
  id: string
  name: string
}

export interface ProviderMachine {
  id: string
  name: string
  region: string
  state: string
  raw_state: string
  size: string
  ipv4?: string
  ipv6?: string
  os?: string
  node?: ProviderNodeRef
  matched_by?: string
  ambiguous?: boolean
  candidates?: ProviderNodeRef[]
}

export interface ProviderMachinesResponse {
  machines: ProviderMachine[]
  fetched_at: string
  cached: boolean
}

export interface AdoptHostKey {
  type: string
  fingerprint: string
}

export type AdoptStatus =
  'adopted' | 'pending_host_key' | 'failed' | 'cancelled'

export interface AdoptResult {
  status: AdoptStatus
  account_id: string
  machine_id: string
  name?: string
  node_id?: string
  host_keys?: AdoptHostKey[]
  key_added?: boolean
  key_removed?: boolean
  public_key?: string
  error?: string
  next_step?: string
  warnings?: string[]
}

export type AdoptJobState = 'queued' | 'running' | 'done' | 'cancelled'

export interface AdoptJobItem {
  machine_id: string
  state: string
  result?: AdoptResult
}

export interface AdoptJob {
  id: string
  account_id: string
  state: AdoptJobState
  items: AdoptJobItem[]
  created_at: string
  finished_at?: string
}

export interface AdoptInput {
  machine_ids: string[]
  // Machine id to the SHA256 fingerprint the user confirmed.
  host_keys?: Record<string, string>
  username?: string
  port?: number
}

export interface ProviderFirewallRule {
  id?: string
  protocol: string
  port: string
  source: string
}

export interface ProviderFirewall {
  firewall_id: string
  name?: string
  synced: boolean
  node_id?: string
  rules: ProviderFirewallRule[]
  owned: ProviderFirewallRule[]
  desired: ProviderFirewallRule[]
  in_sync: boolean
}

export type ProviderWarningCode =
  'missing' | 'destroying' | 'destroyed' | 'suspended'

// ref: 5c1e43e112ca
