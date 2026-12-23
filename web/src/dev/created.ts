// DEV only: keeps apps and databases "created" in a scenario so the next page can open them.
import type { AppListEntry } from '../types/appDetail'
import type { DatabaseListEntry } from '../types/databaseDetail'
import type { ScenarioData } from './fixtures/scenarios'
import { makeApp, makeDatabase } from './fixtures/factories'

export type CreatedStorage = Pick<Storage, 'getItem' | 'setItem'>
export type CreatedKind = 'apps' | 'databases'

interface Created {
  apps: AppListEntry[]
  databases: DatabaseListEntry[]
}

export const CREATED_KEY = 'lr-dev:created'

function load(storage: CreatedStorage | undefined, key: string): Created {
  try {
    const parsed = JSON.parse(storage?.getItem(key) ?? '') as Partial<Created>
    return { apps: parsed.apps ?? [], databases: parsed.databases ?? [] }
  } catch {
    return { apps: [], databases: [] }
  }
}

function text(value: unknown): string | undefined {
  return typeof value === 'string' && value !== '' ? value : undefined
}

export function createResourceMemory(
  data: ScenarioData,
  scenario: string,
  storage?: CreatedStorage,
) {
  const key = `${CREATED_KEY}:${scenario}`
  const created = load(storage, key)
  const live: ScenarioData = {
    ...data,
    apps: [...data.apps, ...created.apps],
    databases: [...data.databases, ...created.databases],
  }

  // Returns the new row, or the HTTP status that refuses it.
  function create(
    kind: CreatedKind,
    body: unknown,
  ): AppListEntry | DatabaseListEntry | 400 | 409 {
    const req = (body ?? {}) as Record<string, unknown>
    const name = text(req.name)
    if (!name) return 400
    if (live[kind].some((row) => row.name === name)) return 409
    const placement = {
      project_id: text(req.project_id),
      node_id: text(req.node_id),
    }
    let row: AppListEntry | DatabaseListEntry
    if (kind === 'apps') {
      const app = makeApp(name, {
        ...placement,
        image: text(req.image) ?? '',
        port: typeof req.port === 'number' ? req.port : 3000,
        domains: Array.isArray(req.domains) ? (req.domains as string[]) : [],
      })
      live.apps.push(app)
      created.apps.push(app)
      row = app
    } else {
      const db = makeDatabase(
        name,
        text(req.engine) ?? 'postgres',
        text(req.version) ?? '',
        placement,
      )
      live.databases.push(db)
      created.databases.push(db)
      row = db
    }
    try {
      storage?.setItem(key, JSON.stringify(created))
    } catch {
      // A full or blocked storage only costs the memory across reloads.
    }
    return row
  }

  return { data: live, create }
}

// ref: edc860736052
