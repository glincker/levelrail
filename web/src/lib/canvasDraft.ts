import type {
  ProjectTopologyEdge,
  ProjectTopologyGraph,
  ProjectTopologyNode,
} from '../types/projectTopology'
import type { IacFile } from '../queries/iac'
import type { AppConnection } from '../queries/appConnections'

export type DraftEngine = 'postgres' | 'redis' | 'mysql'

export type DraftOp =
  | { id: string; type: 'add-app'; name: string; image: string; port: number }
  | {
      id: string
      type: 'add-database'
      name: string
      engine: DraftEngine
      version: string
    }
  | {
      id: string
      type: 'connect'
      app: string
      database: string
      envVar: string
    }
  | {
      id: string
      type: 'disconnect'
      app: string
      database: string
      // Id of the remove op that queued this disconnect, so undo drops both.
      via?: string
    }
  | { id: string; type: 'add-template'; templateId: string; name: string }
  | {
      id: string
      type: 'add-service-ref'
      app: string
      target: string
      envVar: string
    }
  | { id: string; type: 'remove-app'; name: string }
  | { id: string; type: 'remove-database'; name: string }
  // Queued actions on a live app; nothing is sent until the review is applied.
  | { id: string; type: 'restart-app'; app: string }
  | { id: string; type: 'redeploy-app'; app: string }
  // A host routed to an app; fromApp is set when it moves off another app.
  | {
      id: string
      type: 'route-domain'
      app: string
      host: string
      fromApp?: string
    }

export type RemovalStep = { kind: 'app' | 'database'; name: string }

export type ConnectionStep =
  | { kind: 'connect'; app: string; database: string; envVar: string }
  | { kind: 'disconnect'; app: string; database: string; envVar: string }
  | { kind: 'template'; name: string; templateId: string }
  | { kind: 'domain'; app: string; host: string; fromApp?: string }
  | { kind: 'restart'; app: string }
  | { kind: 'redeploy'; app: string }
  // port is the target's known port, or null when only the apply can tell.
  | {
      kind: 'service-ref'
      app: string
      target: string
      envVar: string
      port: number | null
    }

export const DRAFT_ENGINES: readonly DraftEngine[] = [
  'postgres',
  'redis',
  'mysql',
]

const NAME_RE = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/
const ENV_VAR_RE = /^[A-Za-z_][A-Za-z0-9_]*$/

// Mirrors the server cap: a note is one short activity line, not a description.
export const DRAFT_NOTE_MAX = 280

export const appNodeId = (name: string) => `app:${name}`
export const databaseNodeId = (name: string) => `database:${name}`

export type NameError = 'required' | 'format' | 'taken'

export function validateNewName(
  raw: string,
  graph: ProjectTopologyGraph,
  kind: 'app' | 'database',
): NameError | null {
  const name = raw.trim()
  if (!name) return 'required'
  if (!NAME_RE.test(name)) return 'format'
  const id = kind === 'app' ? appNodeId(name) : databaseNodeId(name)
  return graph.nodes.some((n) => n.id === id) ? 'taken' : null
}

// First free name for a new item: postgres, postgres-2, postgres-3.
export function suggestName(
  base: string,
  graph: ProjectTopologyGraph,
  kind: 'app' | 'database',
): string {
  for (let i = 1; ; i++) {
    const name = i === 1 ? base : `${base}-${i}`
    if (validateNewName(name, graph, kind) !== 'taken') return name
  }
}

export function validateEnvVar(raw: string): boolean {
  return raw === '' || ENV_VAR_RE.test(raw)
}

export function validatePort(port: number): boolean {
  return Number.isInteger(port) && port >= 1 && port <= 65535
}

// Removing an op from the draft also drops any connection that pointed at it,
// and the disconnects a queued removal added.
export function removeOp(ops: readonly DraftOp[], id: string): DraftOp[] {
  const target = ops.find((o) => o.id === id)
  if (!target) return [...ops]
  return ops.filter((o) => {
    if (o.id === id) return false
    if (o.type === 'disconnect' && o.via === id) return false
    if (target.type === 'add-app' || target.type === 'add-template') {
      return (
        (!('app' in o) || o.app !== target.name) &&
        (o.type !== 'add-service-ref' || o.target !== target.name)
      )
    }
    if (target.type === 'add-database') {
      return !('database' in o) || o.database !== target.name
    }
    return true
  })
}

export function addConnection(
  ops: readonly DraftOp[],
  graph: ProjectTopologyGraph,
  app: string,
  database: string,
  envVar: string,
  id: string,
): DraftOp[] {
  const exists = effectiveGraph(graph, ops).edges.some(
    (e) =>
      e.kind === 'database_binding' &&
      e.from === appNodeId(app) &&
      e.to === databaseNodeId(database),
  )
  if (exists) return [...ops]
  const undone = ops.find(
    (o) => o.type === 'disconnect' && o.app === app && o.database === database,
  )
  if (undone) return ops.filter((o) => o.id !== undone.id)
  return [...ops, { id, type: 'connect', app, database, envVar }]
}

// A drawn edge is either a draft connect (drop it) or a live one (queue a disconnect).
export function removeConnection(
  ops: readonly DraftOp[],
  app: string,
  database: string,
  id: string,
): DraftOp[] {
  const draft = ops.find(
    (o) => o.type === 'connect' && o.app === app && o.database === database,
  )
  if (draft) return ops.filter((o) => o.id !== draft.id)
  if (
    ops.some(
      (o) =>
        o.type === 'disconnect' && o.app === app && o.database === database,
    )
  ) {
    return [...ops]
  }
  return [...ops, { id, type: 'disconnect', app, database }]
}

// Queues removal of an applied app or database plus a disconnect for each of
// its live connections, and drops draft connects that pointed at it.
export function queueRemoval(
  ops: readonly DraftOp[],
  graph: ProjectTopologyGraph,
  node: Pick<ProjectTopologyNode, 'id' | 'kind' | 'label' | 'draft'>,
  newId: () => string,
): DraftOp[] {
  if (node.draft || (node.kind !== 'app' && node.kind !== 'database')) {
    return [...ops]
  }
  const type = node.kind === 'app' ? 'remove-app' : 'remove-database'
  if (ops.some((o) => o.type === type && o.name === node.label)) {
    return [...ops]
  }
  const id = newId()
  const touches = (o: DraftOp) =>
    node.kind === 'app'
      ? 'app' in o && o.app === node.label
      : 'database' in o && o.database === node.label
  const next = ops.filter(
    (o) =>
      !(o.type === 'connect' && touches(o)) &&
      !(
        node.kind === 'app' &&
        (o.type === 'restart-app' || o.type === 'redeploy-app') &&
        o.app === node.label
      ),
  )
  next.push({ id, type, name: node.label })
  for (const e of effectiveGraph(graph, ops).edges) {
    if (e.kind !== 'database_binding') continue
    const app = e.from.replace(/^app:/, '')
    const database = e.to.replace(/^database:/, '')
    if (!touches({ id: '', type: 'disconnect', app, database })) continue
    next.push({ id: newId(), type: 'disconnect', app, database, via: id })
  }
  return next
}

export type AppActionType = 'restart-app' | 'redeploy-app'

// Queues a restart or redeploy of a live app once; a removed app takes none.
export function queueAppAction(
  ops: readonly DraftOp[],
  node: Pick<ProjectTopologyNode, 'kind' | 'label' | 'draft' | 'removed'>,
  type: AppActionType,
  id: string,
): DraftOp[] {
  if (node.kind !== 'app' || node.draft || node.removed) return [...ops]
  const dup = ops.some(
    (o) =>
      (o.type === type && o.app === node.label) ||
      (o.type === 'remove-app' && o.name === node.label),
  )
  return dup ? [...ops] : [...ops, { id, type, app: node.label }]
}

export const removalSteps = (ops: readonly DraftOp[]): RemovalStep[] => [
  ...ops.flatMap((o) =>
    o.type === 'remove-app' ? [{ kind: 'app' as const, name: o.name }] : [],
  ),
  ...ops.flatMap((o) =>
    o.type === 'remove-database'
      ? [{ kind: 'database' as const, name: o.name }]
      : [],
  ),
]

export const hasRemovals = (ops: readonly DraftOp[]) =>
  ops.some((o) => o.type === 'remove-app' || o.type === 'remove-database')

// The graph the canvas draws: live topology plus the draft, new nodes marked Draft.
export function effectiveGraph(
  graph: ProjectTopologyGraph,
  ops: readonly DraftOp[],
): ProjectTopologyGraph {
  if (ops.length === 0) return graph
  const nodes: ProjectTopologyNode[] = [...graph.nodes]
  let edges: ProjectTopologyEdge[] = [...graph.edges]
  for (const op of ops) {
    if (op.type === 'add-app') {
      nodes.push({
        id: appNodeId(op.name),
        kind: 'app',
        label: op.name,
        draft: true,
      })
    } else if (op.type === 'add-database') {
      nodes.push({
        id: databaseNodeId(op.name),
        kind: 'database',
        label: op.name,
        draft: true,
        engine: op.engine,
      })
    } else if (op.type === 'add-template') {
      nodes.push({
        id: appNodeId(op.name),
        kind: 'app',
        label: op.name,
        draft: true,
      })
    } else if (op.type === 'add-service-ref') {
      edges.push({
        from: appNodeId(op.app),
        to: appNodeId(op.target),
        kind: 'depends_on',
      })
    } else if (op.type === 'connect') {
      edges.push({
        from: appNodeId(op.app),
        to: databaseNodeId(op.database),
        kind: 'database_binding',
      })
    } else if (
      op.type === 'route-domain' ||
      op.type === 'restart-app' ||
      op.type === 'redeploy-app'
    ) {
      continue
    } else if (op.type === 'remove-app' || op.type === 'remove-database') {
      const id =
        op.type === 'remove-app' ? appNodeId(op.name) : databaseNodeId(op.name)
      const i = nodes.findIndex((n) => n.id === id)
      const hit = nodes[i]
      if (hit) nodes[i] = { ...hit, removed: true }
    } else {
      edges = edges.filter(
        (e) =>
          !(
            e.kind === 'database_binding' &&
            e.from === appNodeId(op.app) &&
            e.to === databaseNodeId(op.database)
          ),
      )
    }
  }
  return { nodes, edges }
}

// Files for POST /api/v1/apply/plan. JSON is valid YAML, so values are escaped by JSON.stringify.
export function draftFiles(
  ops: readonly DraftOp[],
  projectName: string,
): IacFile[] {
  const files: IacFile[] = []
  for (const op of ops) {
    if (op.type === 'add-app') {
      files.push({
        name: `canvas-app-${op.name}.yaml`,
        content: JSON.stringify(
          {
            version: 1,
            kind: 'App',
            metadata: { name: op.name },
            spec: {
              project: projectName,
              service: {
                build: { type: 'image', image: op.image },
                port: op.port,
              },
            },
          },
          null,
          2,
        ),
      })
    } else if (op.type === 'add-database') {
      const spec: Record<string, string> = {
        engine: op.engine,
        project: projectName,
      }
      if (op.version.trim()) spec.version = op.version.trim()
      files.push({
        name: `canvas-database-${op.name}.yaml`,
        content: JSON.stringify(
          { version: 1, kind: 'Database', metadata: { name: op.name }, spec },
          null,
          2,
        ),
      })
    }
  }
  return files
}

// Wires one app to another by an env var holding the target's internal URL. The
// URL is built at apply time from the target's name and port, never a secret.
export function addServiceRef(
  ops: readonly DraftOp[],
  graph: ProjectTopologyGraph,
  app: string,
  target: string,
  envVar: string,
  id: string,
): DraftOp[] {
  if (app === target) return [...ops]
  const dup = ops.some(
    (o) => o.type === 'add-service-ref' && o.app === app && o.envVar === envVar,
  )
  const known = new Set(effectiveGraph(graph, ops).nodes.map((n) => n.id))
  if (dup || !known.has(appNodeId(app)) || !known.has(appNodeId(target))) {
    return [...ops]
  }
  return [...ops, { id, type: 'add-service-ref', app, target, envVar }]
}

// Queues one route per host; a later drop of the same host replaces the earlier one.
export function addDomainRoute(
  ops: readonly DraftOp[],
  app: string,
  host: string,
  fromApp: string | undefined,
  id: string,
): DraftOp[] {
  const kept = ops.filter(
    (o) => !(o.type === 'route-domain' && o.host === host),
  )
  return [...kept, { id, type: 'route-domain', app, host, fromApp }]
}

export const serviceRefUrl = (target: string, port: number | null) =>
  port ? `http://${target}:${port}` : `http://${target}`

// Ports of apps the draft adds itself; live apps are looked up at review time.
export function draftPorts(ops: readonly DraftOp[]): Record<string, number> {
  const out: Record<string, number> = {}
  for (const o of ops) if (o.type === 'add-app') out[o.name] = o.port
  return out
}

export const serviceRefTargets = (ops: readonly DraftOp[]): string[] =>
  Array.from(
    new Set(
      ops.flatMap((o) => (o.type === 'add-service-ref' ? [o.target] : [])),
    ),
  )

export interface ResolvedSteps {
  steps: ConnectionStep[]
  // Edges the connections API does not own (declared in app.yaml), left untouched.
  unsupported: { app: string; database: string }[]
}

export function resolveConnectionSteps(
  ops: readonly DraftOp[],
  live: Readonly<Record<string, readonly AppConnection[]>>,
  ports: Readonly<Record<string, number>> = {},
): ResolvedSteps {
  const steps: ConnectionStep[] = []
  const unsupported: { app: string; database: string }[] = []
  for (const op of ops) {
    if (op.type === 'add-template') {
      steps.push({
        kind: 'template',
        name: op.name,
        templateId: op.templateId,
      })
    } else if (op.type === 'route-domain') {
      steps.push({
        kind: 'domain',
        app: op.app,
        host: op.host,
        fromApp: op.fromApp,
      })
    } else if (op.type === 'add-service-ref') {
      steps.push({
        kind: 'service-ref',
        app: op.app,
        target: op.target,
        envVar: op.envVar,
        port: ports[op.target] ?? null,
      })
    } else if (op.type === 'connect') {
      steps.push({
        kind: 'connect',
        app: op.app,
        database: op.database,
        envVar: op.envVar,
      })
    } else if (op.type === 'disconnect') {
      const matches = (live[op.app] ?? []).filter(
        (c) => c.database_name === op.database,
      )
      if (matches.length === 0) {
        unsupported.push({ app: op.app, database: op.database })
      }
      for (const c of matches) {
        steps.push({
          kind: 'disconnect',
          app: op.app,
          database: op.database,
          envVar: c.env_var,
        })
      }
    }
  }
  // Run last, so they act on the app after its config and wiring changed.
  for (const op of ops) {
    if (op.type === 'restart-app') steps.push({ kind: 'restart', app: op.app })
    else if (op.type === 'redeploy-app') {
      steps.push({ kind: 'redeploy', app: op.app })
    }
  }
  return { steps, unsupported }
}

export const hasPlanOps = (ops: readonly DraftOp[]) =>
  ops.some((o) => o.type === 'add-app' || o.type === 'add-database')

export const disconnectApps = (ops: readonly DraftOp[]): string[] =>
  Array.from(
    new Set(ops.flatMap((o) => (o.type === 'disconnect' ? [o.app] : []))),
  )
