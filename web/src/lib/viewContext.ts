// View context shared by Dashboard and Canvas: which node is in focus and
// which registry tab is open. Pure helpers, unknown values are dropped.

import { parityById } from './parity/registry'

export const NODE_PARAM = 'node'
export const TAB_PARAM = 'tab'

export type ContextNodeKind = 'app' | 'database' | 'group' | 'server'

export interface ContextNode {
  kind: ContextNodeKind
  name: string
}

export interface ViewContext {
  node?: string
  tab?: string
}

export function parseNode(v: unknown): ContextNode | undefined {
  if (typeof v !== 'string') return undefined
  const m = /^(app|database|group|server):(.+)$/.exec(v)
  if (!m || !m[2]) return undefined
  return { kind: m[1] as ContextNodeKind, name: m[2] }
}

export function formatNode(n: ContextNode): string {
  return `${n.kind}:${n.name}`
}

function tabKnown(kind: ContextNodeKind, tab: string): boolean {
  if (kind === 'group' || kind === 'server') return false
  return parityById(`${kind === 'app' ? 'app' : 'db'}.${tab}`) !== undefined
}

// A tab only means something next to a node of the matching kind.
export function normalizeViewContext(search: {
  node?: unknown
  tab?: unknown
}): ViewContext {
  const node = parseNode(search.node)
  if (!node) return {}
  const out: ViewContext = { node: formatNode(node) }
  if (typeof search.tab === 'string' && tabKnown(node.kind, search.tab)) {
    out.tab = search.tab
  }
  return out
}

// Dashboard path for the focused node and tab, or its row anchor when no tab.
export function dashboardPathFor(ctx: ViewContext): string | undefined {
  const node = parseNode(ctx.node)
  // A group frame has no dashboard page.
  if (!node || node.kind === 'group') return undefined
  // A server is keyed by node id and has no tab routes.
  if (node.kind === 'server') return `/nodes/${encodeURIComponent(node.name)}`
  const base = `/${node.kind === 'app' ? 'apps' : 'databases'}/${encodeURIComponent(node.name)}`
  const tab = normalizeViewContext(ctx).tab
  return tab ? `${base}/${tab}` : base
}

// Inverse of dashboardPathFor, for arriving on a canvas from a tab route.
export function contextFromPath(pathname: string): ViewContext {
  const m = /^\/(apps|databases)\/([^/]+)(?:\/([^/]+))?\/?$/.exec(pathname)
  if (!m || !m[2]) return {}
  let name: string
  try {
    name = decodeURIComponent(m[2])
  } catch {
    return {}
  }
  const kind: ContextNodeKind = m[1] === 'apps' ? 'app' : 'database'
  return normalizeViewContext({ node: `${kind}:${name}`, tab: m[3] })
}

// Selection for the canvas inspector: topology node id plus tab slug.
export function canvasSelection(
  ctx: ViewContext,
): { nodeId: string; tab?: string } | undefined {
  const n = normalizeViewContext(ctx)
  // Groups focus the camera, they are not an inspector selection.
  if (parseNode(n.node)?.kind === 'group') return undefined
  const parsed = parseNode(n.node)
  if (!parsed) return undefined
  // Topology ids for servers are node:<id>, the context keeps server:<id>.
  const nodeId = parsed.kind === 'server' ? `node:${parsed.name}` : n.node
  return nodeId ? { nodeId, tab: n.tab } : undefined
}

export function rowAnchorId(n: ContextNode): string {
  return `node-${n.kind}-${n.name}`
}

// ref: 0890333a2657
