// Wire types for GET /api/v1/projects/{id}/topology
// (internal/api/topology.go's handleGetProjectTopology /
// internal/api/topology_graph.go's buildTopologyGraph): a project-scoped
// diagram of how its apps, databases, and shared volumes actually
// relate. Unlike GET /api/v1/network/topology (types/networkTopology.ts),
// which groups by node and only knows about app-to-database
// connections, this is grouped by resource kind and carries every edge
// kind buildTopologyGraph derives: database bindings, depends_on,
// volume attachments, and egress allow-rules that resolve to another
// app in the same project.

export type ProjectTopologyNodeKind =
  | 'app'
  | 'database'
  | 'volume'
  | 'domain'
  | 'load_balancer'
  | 'node'
  | 'ingress'
  | 'cron'
  | 'pipeline'

export type ProjectTopologyEdgeKind =
  | 'database_binding'
  | 'depends_on'
  | 'volume_attachment'
  | 'egress_allow'
  | 'routing'
  | 'load_balances'
  | 'placed_on'
  | 'runs_for'

// Mirrors internal/api/app_status.go's appStatusSummary exactly, the
// same wire shape GET /api/v1/apps and GET /api/v1/databases already
// use for their own list rows (types/appDetail.ts's AppStatusSummary):
// one status convention, reused here rather than invented again.
export interface ProjectTopologyStatus {
  label: string
  variant: 'muted' | 'destructive' | 'success'
}

// Mirrors topologyFacts in internal/api/topology_facts.go; every field is optional.
export interface ProjectTopologyNodeFacts {
  icon?: string
  state?: string
  cert_source?: string
  cert_status?: string
  days_left?: number
  dns_ok?: boolean
  dns_records?: number
  // Domain nodes: public CA name, wildcard coverage and how many visible domains share the certificate.
  cert_issuer?: string
  cert_wildcard?: boolean
  cert_shared_count?: number
  schedule?: string
  last_result?: string
  last_run_at?: string
  next_run_at?: string
  branch?: string
  // App nodes: last repository segment of the image, for the brand logo.
  image?: string
  // App nodes: deploy history facts, absent when history is unavailable.
  deployed?: boolean
  last_deploy_at?: string
  replicas_desired?: number
}

export interface ProjectTopologyNode {
  id: string
  kind: ProjectTopologyNodeKind
  label: string
  status?: ProjectTopologyStatus
  facts?: ProjectTopologyNodeFacts
  // Client-only: set by the Canvas beta on nodes that exist only in the draft.
  draft?: boolean
  // Client-only: a service from a pasted compose file that is not created yet.
  ghost?: boolean
  // Client-only: set by the Canvas beta on applied nodes queued for removal.
  removed?: boolean
  // Client-only: engine of a draft database, for its brand logo.
  engine?: string
}

export interface ProjectTopologyEdge {
  from: string
  to: string
  kind: ProjectTopologyEdgeKind
  // Routing edges only: the app's saved port and its protocol.
  port?: number
  protocol?: string
}

export interface ProjectTopologyGraph {
  nodes: ProjectTopologyNode[]
  edges: ProjectTopologyEdge[]
}
