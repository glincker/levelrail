import type { DomainRisk } from './nodeOnboarding'
export type NodeMoveKind = 'app' | 'database'

export type NodeMovePhase =
  | 'preflight'
  | 'prepull'
  | 'stop_source'
  | 'copy_volumes'
  | 'place'
  | 'verify'
  | 'stop_old'
  | 'finalize'
  | 'rollback'
  | 'done'

export type NodeMoveStatus = 'running' | 'succeeded' | 'failed' | 'rolled_back'

export type NodeMoveOutcome = 'ok' | 'retry' | 'failed' | 'waiting'

export interface NodeMoveStep {
  phase: NodeMovePhase
  outcome: NodeMoveOutcome
  message?: string
  at: string
}

export interface NodeMove {
  id: string
  kind: NodeMoveKind
  resource: string
  from_node_id: string
  to_node_id: string
  stateful: boolean
  volumes: string[]
  phase: NodeMovePhase
  status: NodeMoveStatus
  error?: string
  drain_id?: string
  cancel_requested?: boolean
  // Only on the start response: how stateful data is carried.
  method?: 'volume_copy' | 'logical_dump_restore'
  steps: NodeMoveStep[]
  // Only while volume data is being copied; unknown values are omitted.
  progress?: {
    bytes_copied: number
    total_bytes?: number
    seconds_left?: number
  }
  started_at: string
  updated_at: string
  finished_at?: string
}

// Dry run of a move; method and image_transfer are absent when refused.
export interface MovePreview {
  kind: NodeMoveKind
  resource: string
  from_node_id: string
  to_node_id: string
  stateful: boolean
  volumes: string[]
  method?: 'volume_copy' | 'logical_dump_restore' | ImageTransfer
  image_transfer?: ImageTransfer
  downtime: boolean
  data_size_bytes?: number
  allowed: boolean
  refusal?: string
  retryable?: boolean
  // The next CLI command to run for a refusal.
  remedy?: string
}

export type ImageTransfer = 'image_stream' | 'image_pull' | 'none'

export interface NodeDrainPlanItem {
  kind: string
  name: string
  target_node: { id: string; name: string } | null
  reason?: string
}

export interface NodeDrainPlan {
  node_id: string
  items: NodeDrainPlanItem[]
  moves: number
  stays: number
  // Only with ?retire=true; absent on a server that cannot check a retire.
  retire?: NodeRetireCheck
}

export interface RetireCloudServer {
  provision_id: string
  provider: string
  region: string
  name: string
  server_id: string
  ip_address: string
  // Already destroyed at the provider, so only the node record is left.
  gone?: boolean
}

export interface RetireVolume {
  name: string
  size_bytes?: number
  moved_from?: string
}

export interface NodeRetireCheck {
  cloud_server?: RetireCloudServer
  cloud_problem?: string
  replicas: string[] | null
  containers: string[] | null
  volumes: RetireVolume[] | null
  moving?: string
  // Why containers and volumes could not be read; the lists then prove nothing.
  unverified?: string
}

export interface NodeDrainBlocked {
  kind: string
  name: string
  reason: string
}

export type NodeDrainStatus = 'running' | 'succeeded' | 'partial' | 'failed'

export type NodeDrainState =
  'running' | 'done' | 'partial' | 'failed' | 'stalled'

export interface NodeDrainProgressInfo {
  state: NodeDrainState
  total: number
  succeeded: number
  failed: number
  rolled_back: number
  running: number
  blocked: number
  percent: number
  eta_seconds?: number
}

export interface NodeDrain {
  id: string
  node_id: string
  target_node_id?: string
  status: NodeDrainStatus
  error?: string
  blocked: NodeDrainBlocked[]
  moves: NodeMove[]
  progress?: NodeDrainProgressInfo
  started_at: string
  updated_at: string
  finished_at?: string
}

export type NodeLabels = Record<string, string>

export interface PlacementRejection {
  node_id: string
  reason: string
}

export type TaintEffect = 'NoSchedule' | 'PreferNoSchedule' | 'NoExecute'

export type TolerationOperator = 'Equal' | 'Exists'

export interface NodeTaint {
  key: string
  value?: string
  effect: TaintEffect
}

export interface PlacementToleration {
  key?: string
  operator?: TolerationOperator
  value?: string
  effect?: TaintEffect
}

export interface AffinityLabelTerm {
  key: string
  op: string
  values?: string[]
}

export interface AffinityWorkloadTerm {
  match: AffinityLabelTerm[]
  topology?: string
  weight?: number
}

export interface PlacementAffinity {
  node_required?: AffinityLabelTerm[]
  node_preferred?: { weight: number; term: AffinityLabelTerm }[]
  together?: AffinityWorkloadTerm[]
  apart?: AffinityWorkloadTerm[]
}

export interface Placement {
  kind: NodeMoveKind
  name: string
  node_id: string
  node_selector: NodeLabels
  tolerations?: PlacementToleration[] | null
  affinity?: PlacementAffinity | null
  eligible_node_ids: string[]
  rejected: PlacementRejection[]
  domain_warnings?: DomainRisk[]
  warnings?: string[]
}

export type MeshPairStatus = 'ok' | 'degraded' | 'down' | 'unknown'

export type MeshLinkState =
  'healthy' | 'stale' | 'never' | 'no_peer' | 'unknown'

export interface MeshLinkView {
  state: MeshLinkState
  last_handshake?: string
  endpoint?: string
}

export interface MeshConnectivityPair {
  a: string
  b: string
  status: MeshPairStatus
  a_to_b: MeshLinkView
  b_to_a: MeshLinkView
  hint?: string
}

export interface MeshConnectivityNode {
  id: string
  name: string
  mesh_address: string
  view_error?: string
  // Control plane to server, not server to server.
  control_rtt_ms?: number
}

export interface MeshConnectivity {
  nodes: MeshConnectivityNode[]
  pairs: MeshConnectivityPair[]
  checked_at: string
}

export interface NodeJoinTokenRequest {
  // Mints a personal builder token (internal/api/nodes.go joinBuildTrust).
  builder?: boolean
  control_plane_addr?: string
  node_name?: string
  mesh?: boolean
  provider?: string
  region?: string
  zone?: string
}
