import { ApiError } from './apiError'
import { healthCheckFrom } from './healthCheckDefaults'
import { SAMPLE_APP } from './firstApp'
import { createApp, deleteApp, fetchApp, setAppDatabase } from '../queries/apps'
import {
  createDatabase,
  deleteDatabase,
  fetchDatabase,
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

async function optional<T>(load: Promise<T>): Promise<T | undefined> {
  try {
    return await load
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return undefined
    throw err
  }
}

export async function readSampleProject(): Promise<SampleState> {
  const projects = await fetchProjects()
  const project = Array.isArray(projects)
    ? projects.find((p) => p.name === SAMPLE_PROJECT.project)
    : undefined
  const [app, database] = await Promise.all([
    optional(fetchApp(SAMPLE_PROJECT.app)),
    optional(fetchDatabase(SAMPLE_PROJECT.database)),
  ])
  const ours = (id: string | undefined) =>
    Boolean(project) && id === project?.id
  const taken: string[] = []
  if (app && !ours(app.project_id)) taken.push(SAMPLE_PROJECT.app)
  if (database && !ours(database.project_id)) {
    taken.push(SAMPLE_PROJECT.database)
  }
  const ownApp = app && ours(app.project_id) ? app : undefined
  return {
    projectId: project?.id,
    app: Boolean(ownApp),
    database:
      database && ours(database.project_id)
        ? {
            provisionState: database.provision_state,
            reason: database.provision_reason,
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
  const projectId =
    state.projectId ?? (await createProject(SAMPLE_PROJECT.project)).id
  if (!state.database) {
    await createDatabase({
      name: SAMPLE_PROJECT.database,
      engine: SAMPLE_PROJECT.engine,
      version: SAMPLE_PROJECT.version,
      project_id: projectId,
    })
  }
  if (!state.app) {
    await createApp({
      name: SAMPLE_PROJECT.app,
      image: SAMPLE_APP.image,
      port: SAMPLE_APP.port,
      health: healthCheckFrom(true, SAMPLE_APP.readinessPath),
      project_id: projectId,
    })
  }
  if (!state.linked) {
    await setAppDatabase(SAMPLE_PROJECT.app, {
      databaseName: SAMPLE_PROJECT.database,
      envVar: SAMPLE_PROJECT.envVar,
    })
  }
}

/** Deletes only resources inside the sample project; the database is never force deleted. */
export async function removeSampleProject(): Promise<void> {
  const state = await readSampleProject()
  if (state.app) await deleteApp(SAMPLE_PROJECT.app)
  if (state.database) {
    await deleteDatabase({ name: SAMPLE_PROJECT.database, deleteData: true })
  }
  if (state.projectId && state.taken.length === 0) {
    await deleteProject({ id: state.projectId, cascade: false })
  }
}
