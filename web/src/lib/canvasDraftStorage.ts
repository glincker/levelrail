import type { CanvasPositions } from './infraCanvasLayout'
import { DRAFT_ENGINES, type DraftOp } from './canvasDraft'
import type { ProjectTopologyGraph } from '../types/projectTopology'

const VERSION = 1
export const draftStorageKey = (projectId: string) =>
  `levelrail.canvas.draft.v${VERSION}.${projectId}`

export interface StoredDraft {
  ops: DraftOp[]
  placements: CanvasPositions
  // Optional one line note shown with the deploy.
  note?: string
}

const isObj = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v)
const str = (v: unknown): v is string => typeof v === 'string' && v !== ''

export function isOp(v: unknown): v is DraftOp {
  if (!isObj(v) || !str(v.id)) return false
  switch (v.type) {
    case 'add-app':
      return str(v.name) && str(v.image) && typeof v.port === 'number'
    case 'add-database':
      return (
        str(v.name) &&
        // Blank means the default image tag, and the server keeps it blank.
        typeof v.version === 'string' &&
        DRAFT_ENGINES.some((e) => e === v.engine)
      )
    case 'connect':
      return str(v.app) && str(v.database) && typeof v.envVar === 'string'
    case 'disconnect':
      return str(v.app) && str(v.database)
    case 'add-template':
      return str(v.templateId) && str(v.name)
    case 'add-service-ref':
      return str(v.app) && str(v.target) && str(v.envVar)
    case 'route-domain':
      return (
        str(v.app) && str(v.host) && (v.fromApp === undefined || str(v.fromApp))
      )
    case 'restart-app':
    case 'redeploy-app':
      return str(v.app)
    case 'remove-app':
    case 'remove-database':
      return str(v.name)
    default:
      return false
  }
}

const isPoint = (v: unknown): v is { x: number; y: number } =>
  isObj(v) && typeof v.x === 'number' && typeof v.y === 'number'

// Drops entries that point at apps or databases that no longer exist.
export function pruneDraft(
  draft: StoredDraft,
  live: ProjectTopologyGraph,
): StoredDraft {
  const apps = new Set(
    live.nodes.filter((n) => n.kind === 'app').map((n) => n.label),
  )
  const dbs = new Set(
    live.nodes.filter((n) => n.kind === 'database').map((n) => n.label),
  )
  const ops: DraftOp[] = []
  for (const op of draft.ops) {
    if (op.type === 'add-app' || op.type === 'add-template') apps.add(op.name)
    else if (op.type === 'add-service-ref') {
      if (!apps.has(op.app) || !apps.has(op.target)) continue
    } else if (op.type === 'restart-app' || op.type === 'redeploy-app') {
      if (!apps.has(op.app)) continue
    } else if (op.type === 'route-domain') {
      if (!apps.has(op.app) || (op.fromApp && !apps.has(op.fromApp))) continue
    } else if (op.type === 'add-database') dbs.add(op.name)
    else if (op.type === 'remove-app') {
      if (!apps.has(op.name)) continue
    } else if (op.type === 'remove-database') {
      if (!dbs.has(op.name)) continue
    } else if (!apps.has(op.app) || !dbs.has(op.database)) continue
    ops.push(op)
  }
  const added = new Set(
    ops.flatMap((o) =>
      o.type === 'add-app' || o.type === 'add-template'
        ? [`app:${o.name}`]
        : o.type === 'add-database'
          ? [`database:${o.name}`]
          : [],
    ),
  )
  const placements: CanvasPositions = {}
  for (const [id, at] of Object.entries(draft.placements)) {
    if (added.has(id)) placements[id] = at
  }
  return { ops, placements, ...(draft.note ? { note: draft.note } : {}) }
}

export function loadDraft(projectId: string): StoredDraft | null {
  try {
    const raw = window.localStorage.getItem(draftStorageKey(projectId))
    if (!raw) return null
    const parsed: unknown = JSON.parse(raw)
    if (
      !isObj(parsed) ||
      parsed.v !== VERSION ||
      !Array.isArray(parsed.ops) ||
      !parsed.ops.every(isOp) ||
      !isObj(parsed.placements) ||
      !Object.values(parsed.placements).every(isPoint)
    ) {
      clearDraft(projectId)
      return null
    }
    return {
      ops: parsed.ops,
      placements: parsed.placements as CanvasPositions,
      ...(typeof parsed.note === 'string' && parsed.note
        ? { note: parsed.note }
        : {}),
    }
  } catch {
    clearDraft(projectId)
    return null
  }
}

export function saveDraft(projectId: string, draft: StoredDraft): void {
  if (draft.ops.length === 0) return clearDraft(projectId)
  try {
    window.localStorage.setItem(
      draftStorageKey(projectId),
      JSON.stringify({ v: VERSION, ...draft }),
    )
  } catch {
    // Storage can be blocked or full; the draft just stays in memory.
  }
}

export function clearDraft(projectId: string): void {
  try {
    window.localStorage.removeItem(draftStorageKey(projectId))
  } catch {
    // Nothing to clear when storage is unavailable.
  }
}

export interface ServerCanvasDraft extends StoredDraft {
  // Empty when the server holds no draft for the project.
  hash: string
}

// One time move of a browser-only draft to the server; the local copy then stays
// only as the offline cache the next save refreshes.
export async function migrateLocalDraft(
  projectId: string,
  server: ServerCanvasDraft,
  put: (draft: StoredDraft) => Promise<ServerCanvasDraft>,
): Promise<ServerCanvasDraft> {
  if (server.hash !== '') return server
  const local = loadDraft(projectId)
  if (!local || local.ops.length === 0) return server
  try {
    const saved = await put(local)
    clearDraft(projectId)
    return saved
  } catch {
    // Offline or refused: the local copy stays and the next load retries.
    return server
  }
}

// ref: c82311e77306
