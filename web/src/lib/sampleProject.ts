import { ApiError } from './apiError'
import { HeldError } from './heldAction'
import { healthCheckFrom } from './healthCheckDefaults'
import { SAMPLE_APP } from './firstApp'
import {
  createApp,
  deleteApp,
  fetchApp,
  fetchApps,
  setAppDatabase,
} from '../queries/apps'
import {
  createDatabase,
  deleteDatabase,
  fetchDatabase,
  fetchDatabases,
} from '../queries/databases'
import {
  createProject,
  deleteProject,
  fetchProjects,
} from '../queries/projects'

export const SAMPLE_PROJECT = {
  project: 'Sample project',
  app: 'sample-project-web',
  database: 'sample-project-db',
  engine: 'postgres',
  version: '16',
  envVar: 'DATABASE_URL',
} as const

export interface SampleState {
  projectId?: string
  /** Present only when the resource belongs to the sample project. */
  app: boolean
  database?: { provisionState?: 'pending' | 'failed'; reason?: string }
  linked: boolean
  /** A same-named resource outside the sample project, never touched. */
  taken: string[]
}

const OWNER_KEY = 'levelrail.sample-project'

interface Owned {
  projectId: string
  app: boolean
  database: boolean
}

// Falls back to memory when storage is blocked, so removal still works in this tab.
let memory: string | null = null

function readOwned(): Owned | undefined {
  let raw = memory
  try {
    raw = window.localStorage.getItem(OWNER_KEY) ?? memory
  } catch {
    // storage blocked
  }
  if (!raw) return undefined
  try {
    const v = JSON.parse(raw) as Partial<Owned> | null
    if (typeof v?.projectId !== 'string') return undefined
    return {
      projectId: v.projectId,
      app: v.app === true,
      database: v.database === true,
    }
  } catch {
    return undefined
  }
}

function writeOwned(owned: Owned | undefined): void {
  memory = owned ? JSON.stringify(owned) : null
  try {
    if (memory) window.localStorage.setItem(OWNER_KEY, memory)
    else window.localStorage.removeItem(OWNER_KEY)
  } catch {
    // storage blocked
  }
}

// Asks the list first, so a page view without the sample logs no 404s.
async function optional<T>(
  name: string,
  list: () => Promise<{ name: string }[]>,
  load: (name: string) => Promise<T>,
): Promise<T | undefined> {
  const known = await list()
  if (Array.isArray(known) && !known.some((k) => k.name === name)) {
    return undefined
  }
  try {
    return await load(name)
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return undefined
    throw err
  }
}

export async function readSampleProject(): Promise<SampleState> {
  const projects = await fetchProjects()
  const owned = readOwned()
  // Names are not unique, so only the remembered id counts as the sample project.
  const project = Array.isArray(projects)
    ? projects.find((p) => p.id === owned?.projectId)
    : undefined
  const [app, database] = await Promise.all([
    optional(SAMPLE_PROJECT.app, () => fetchApps(), fetchApp),
    optional(SAMPLE_PROJECT.database, () => fetchDatabases(), fetchDatabase),
  ])
  const ownApp =
    project &&
    owned?.app &&
    app?.project_id === project.id &&
    app.image === SAMPLE_APP.image
      ? app
      : undefined
  const ownDatabase =
    project &&
    owned?.database &&
    database?.project_id === project.id &&
    database.engine === SAMPLE_PROJECT.engine
      ? database
      : undefined
  const taken: string[] = []
  if (app && !ownApp) taken.push(SAMPLE_PROJECT.app)
  if (database && !ownDatabase) taken.push(SAMPLE_PROJECT.database)
  return {
    projectId: project?.id,
    app: Boolean(ownApp),
    database: ownDatabase
      ? {
          provisionState: ownDatabase.provision_state,
          reason: ownDatabase.provision_reason,
        }
      : undefined,
    linked:
      ownApp?.database_attachment?.database_name === SAMPLE_PROJECT.database,
    taken,
  }
}

/** Creates whatever is still missing, so a retry after a partial failure is safe. */
export async function createSampleProject(): Promise<void> {
  const state = await readSampleProject()
  if (state.taken.length > 0) {
    throw new Error(state.taken.join(', '))
  }
  let owned = state.projectId ? readOwned() : undefined
  if (!owned) {
    const { id } = await createProject(SAMPLE_PROJECT.project)
    owned = { projectId: id, app: false, database: false }
    writeOwned(owned)
  }
  const projectId = owned.projectId
  if (!state.database) {
    await createDatabase({
      name: SAMPLE_PROJECT.database,
      engine: SAMPLE_PROJECT.engine,
      version: SAMPLE_PROJECT.version,
      project_id: projectId,
    })
    owned = { ...owned, database: true }
    writeOwned(owned)
  }
  if (!state.app) {
    await createApp({
      name: SAMPLE_PROJECT.app,
      image: SAMPLE_APP.image,
      port: SAMPLE_APP.port,
      health: healthCheckFrom(true, SAMPLE_APP.readinessPath),
      project_id: projectId,
    })
    writeOwned({ ...owned, app: true })
  }
  if (!state.linked) {
    await setAppDatabase(SAMPLE_PROJECT.app, {
      databaseName: SAMPLE_PROJECT.database,
      envVar: SAMPLE_PROJECT.envVar,
    })
  }
}

/** Deletes only what the sample created, including the database data. */
export async function removeSampleProject(): Promise<void> {
  const state = await readSampleProject()
  if (!state.projectId) {
    throw new Error(
      'This project was not created by the sample here, so nothing was removed.',
    )
  }
  if (state.app) {
    const result = await deleteApp(SAMPLE_PROJECT.app)
    if (result.pendingApproval) throw new HeldError()
  }
  if (state.database) {
    await deleteDatabase({ name: SAMPLE_PROJECT.database, deleteData: true })
  }
  if (state.taken.length === 0) {
    await deleteProject({ id: state.projectId, cascade: false })
    writeOwned(undefined)
  }
}

// ref: 43be79c12929
