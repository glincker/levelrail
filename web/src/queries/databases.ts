// Query-key factory and fetchers for the /databases resource, mirroring
// queries/apps.ts's shape exactly: no ad hoc key arrays inline in
// components, so every route that needs database data imports these
// instead of writing its own fetch call or query key.

import {
  queryOptions,
  type QueryClient,
  useMutation,
  useQuery,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import type {
  DatabaseListEntry,
  DatabaseResource,
  ServiceResources,
} from '../types/databaseDetail'
import type { ReconcileCondition } from '../types/deploy'
import {
  ApiError,
  ExistingVolumeError,
  type ExistingVolumeInfo,
  readErrorMessage,
} from '../lib/apiError'
import { getEnvironmentScope } from '../lib/environmentScope'
import { getProjectScope } from '../lib/projectScope'
import { summarizeDatabaseStatus } from '../lib/databaseStatus'
import { topicPollMs } from '../lib/pollTier'

export const databaseKeys = {
  all: ['databases'] as const,
  list: (environment = '', project = '') =>
    environment === '' && project === ''
      ? ([...databaseKeys.all, 'list'] as const)
      : ([...databaseKeys.all, 'list', { environment, project }] as const),
  detail: (name: string) => [...databaseKeys.all, 'detail', name] as const,
  status: (name: string) => [...databaseKeys.detail(name), 'status'] as const,
}

// Narrow invalidation helpers so mutations share one key shape.
function invalidateDatabaseList(queryClient: QueryClient) {
  void queryClient.invalidateQueries({ queryKey: databaseKeys.list() })
}

// Stopped and asleep databases stay as they are until someone acts.
const SETTLED_LABELS = new Set(['Stopped', 'Asleep'])

// The change stream says nothing when conditions change, so anything unready
// polls: fast while coming up (never slowed by the stream), slower once failing.
function databasePollMs(
  statuses: ({ label: string; variant?: string | null } | undefined)[],
): number | false {
  const unready = statuses.filter(
    (s) => s && s.variant !== 'success' && !SETTLED_LABELS.has(s.label),
  )
  if (unready.length === 0) return false
  const starting = unready.some((s) => s?.variant !== 'destructive')
  return topicPollMs(starting ? 'live' : 'active', 'databases')
}

// Fetches every database from the control plane API. GET
// /api/v1/databases (internal/api/databases.go's handleListDatabases)
// returns databaseListResource, databaseResource plus a batched status
// summary, no cursor, matching fetchApps's own reasoning.
export async function fetchDatabases(
  environment = '',
  project = '',
): Promise<DatabaseListEntry[]> {
  const qs = new URLSearchParams()
  if (environment) qs.set('environment', environment)
  if (project) qs.set('project', project)
  const res = await fetch(
    qs.size ? `/api/v1/databases?${qs.toString()}` : '/api/v1/databases',
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch databases failed: ${res.status}`),
    )
  }
  return ((await res.json()) as DatabaseListEntry[] | null) ?? []
}

// Shared options object between the route loader's
// queryClient.ensureQueryData call and the component's useSuspenseQuery
// call, the same pattern databaseDetailQueryOptions below uses.
export function databaseListQueryOptions() {
  const environment = getEnvironmentScope()
  const project = getProjectScope()
  return queryOptions({
    queryKey: databaseKeys.list(environment, project),
    queryFn: () => fetchDatabases(environment, project),
    refetchInterval: (query) =>
      databasePollMs((query.state.data ?? []).map((d) => d.status)),
  })
}

// useDatabases is databaseListQueryOptions' plain (non-suspense) form,
// the same "component decides its own loading UI, no route-level
// Suspense boundary" shape useBackupTargetsOptional (queries/
// backupTargets.ts) already establishes for a picker component. Unlike
// that hook, retry isn't disabled: GET /api/v1/databases needs no
// optional server config the way backup targets' 501 case does, so an
// ordinary transient failure is worth TanStack Query's default retry.
export function useDatabases(enabled = true) {
  return useQuery({ ...databaseListQueryOptions(), enabled })
}

// Fetches a single database resource for the detail route, GET
// /api/v1/databases/{name} (internal/api/databases.go's
// handleGetDatabase).
export async function fetchDatabase(name: string): Promise<DatabaseResource> {
  const res = await fetch(`/api/v1/databases/${encodeURIComponent(name)}`)
  if (res.status === 404) {
    throw new ApiError(404, `database not found: ${name}`)
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch database failed: ${res.status}`),
    )
  }
  return (await res.json()) as DatabaseResource
}

export function databaseDetailQueryOptions(name: string) {
  return queryOptions({
    queryKey: databaseKeys.detail(name),
    queryFn: () => fetchDatabase(name),
  })
}

// Thin wrapper the detail route's component uses instead of calling
// useSuspenseQuery(databaseDetailQueryOptions(name)) directly, mirroring
// useApp(name)'s shape.
export function useDatabase(name: string) {
  return useSuspenseQuery(databaseDetailQueryOptions(name))
}

// GET /api/v1/databases/{name}/status (internal/api/databases.go's
// handleDatabaseStatus): the same ReconcileCondition[] shape
// deployStatusQueryOptions returns for apps, per the task's frozen
// contract, reused as-is rather than modeled with a new type. This is
// the only place a caller can see that a postgres database exists but
// isn't actually running yet, see databaseResource's own doc comment on
// the backend.
export async function fetchDatabaseStatus(
  name: string,
): Promise<ReconcileCondition[]> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/status`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch database status failed: ${res.status}`,
      ),
    )
  }
  const body = (await res.json()) as ReconcileCondition[] | null
  return body ?? []
}

export function databaseStatusQueryOptions(name: string) {
  return queryOptions({
    queryKey: databaseKeys.status(name),
    queryFn: () => fetchDatabaseStatus(name),
    refetchInterval: (query) =>
      query.state.data
        ? databasePollMs([summarizeDatabaseStatus(query.state.data)])
        : false,
  })
}

export function useDatabaseStatus(name: string) {
  return useSuspenseQuery(databaseStatusQueryOptions(name))
}

// Request body for POST /api/v1/databases (internal/api/databases.go's
// handleCreateDatabase): name/engine/version are the entire
// databaseResource shape minus the response-only node_id, so this
// request type and DatabaseResource are almost the same thing, kept
// separate anyway for the same reason CreateAppRequest is kept separate
// from AppDetail: the request is what a form collects, the response is
// what the server may additionally attach.
// project_id and node_id are both optional and sent directly in this
// same create request, the database-kind counterpart to CreateAppRequest's
// own fields: see that type's own doc comment (queries/apps.ts) for why
// both are safe at create time in a way an ordinary update isn't, and for
// node_id specifically, how an omitted value differs from an explicit one.
export interface CreateDatabaseRequest {
  name: string
  engine: string
  version: string
  project_id?: string
  node_id?: string
  existing_volume?: 'reuse' | 'discard'
  // Stored with the record and applied by the reconciler after the container runs.
  resources?: { memory_bytes?: number; nano_cpus?: number }
  backup_target_id?: string
  backup_schedule?: string
  backup_retain?: number
  backup_retain_days?: number
  // Redis, Valkey and KeyDB only.
  tls?: 'required' | 'optional' | 'off'
  auth?: 'auto' | 'none'
}

// POST /api/v1/databases. Rejects a name that already exists with a 409
// (handleCreateDatabase's own existence check), which readErrorMessage
// below surfaces verbatim so CreateDatabaseDialog can show the real
// server message on a conflict instead of a generic failure.
export async function createDatabase(
  req: CreateDatabaseRequest,
): Promise<CreatedDatabase> {
  const res = await fetch('/api/v1/databases', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (!res.ok) {
    const body = (await res.json().catch(() => null)) as {
      error?: string
      message?: string
      code?: string
      fix?: { id: string; label: string }
      request_id?: string
      volumes?: ExistingVolumeInfo[]
    } | null
    if (res.status === 409 && body?.code === 'existing_volume') {
      throw new ExistingVolumeError(body.error ?? '', body.volumes ?? [])
    }
    throw new ApiError(
      res.status,
      body?.message ?? body?.error ?? `create database failed: ${res.status}`,
      body?.code
        ? { code: body.code, fix: body.fix, requestId: body.request_id }
        : undefined,
    )
  }
  return (await res.json()) as CreatedDatabase
}

// version_resolution is set only when an omitted or "latest" version was resolved.
export type CreatedDatabase = DatabaseResource & {
  version_resolution?: { requested: string; version: string }
}

// Mirrors useCreateApp's cache-write shape: the 201 response already is
// the canonical new DatabaseResource, so it's written straight into the
// detail query's cache (keyed by the name the server echoed back)
// rather than waiting on a refetch, so navigating straight to
// /databases/$name right after creation has data available immediately.
// The list query is invalidated rather than patched in place for the
// same simplicity reasoning useCreateApp gives.
export function useCreateDatabase() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: createDatabase,
    onSuccess: (created) => {
      queryClient.setQueryData(databaseKeys.detail(created.name), created)
      invalidateDatabaseList(queryClient)
    },
  })
}

// DELETE /api/v1/databases/{name}: the API answers 409 while apps still use
// the database unless force is set; the data volume is always kept.
export interface DeleteDatabaseInput {
  name: string
  force?: boolean
  /** Also destroy the data volumes. The server needs the name echoed back. */
  deleteData?: boolean
}

export interface DeleteDatabaseResult {
  dataKept: string
  /** Apps a forced delete detached from the database. */
  detached: string[]
  /** Count of apps not detached, "unknown", or empty. */
  detachFailed: string
}

export async function deleteDatabase({
  name,
  force,
  deleteData,
}: DeleteDatabaseInput): Promise<DeleteDatabaseResult> {
  const params = new URLSearchParams()
  if (force) params.set('force', 'true')
  if (deleteData) {
    params.set('delete_data', 'true')
    params.set('confirm', name)
  }
  const query = params.size > 0 ? `?${params.toString()}` : ''
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}${query}`,
    { method: 'DELETE' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `delete database failed: ${res.status}`),
    )
  }
  const detached = res.headers.get('X-Detached-Apps')?.split(',') ?? []
  const detachFailed = res.headers.get('X-Detach-Failed') ?? ''
  // A message means the database is gone but some of its data is not.
  if (!deleteData || res.status === 204)
    return { dataKept: '', detached, detachFailed }
  const body = (await res.json()) as { message?: string }
  return { dataKept: body.message ?? '', detached, detachFailed }
}

export function useDeleteDatabase() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: deleteDatabase,
    onSuccess: (_data, { name }) => {
      queryClient.removeQueries({ queryKey: databaseKeys.detail(name) })
      invalidateDatabaseList(queryClient)
    },
  })
}

// POST /api/v1/databases/{name}/stop and .../start
// (internal/api/database_stop_start.go's handleStopDatabase/
// handleStartDatabase): sets/clears Suspended, distinct from delete
// (which removes desired state entirely). The reconciler, not this
// request, is what actually removes or recreates the container. No
// request body. Mirrors queries/apps.ts's stopApp/startApp.
async function stopDatabase(name: string): Promise<DatabaseResource> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/stop`,
    {
      method: 'POST',
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `stop database failed: ${res.status}`),
    )
  }
  return (await res.json()) as DatabaseResource
}

async function startDatabase(name: string): Promise<DatabaseResource> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/start`,
    {
      method: 'POST',
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `start database failed: ${res.status}`),
    )
  }
  return (await res.json()) as DatabaseResource
}

export async function restartDatabase(name: string): Promise<DatabaseResource> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/restart`,
    {
      method: 'POST',
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `restart database failed: ${res.status}`),
    )
  }
  return (await res.json()) as DatabaseResource
}

export function useStopDatabase() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: stopDatabase,
    onSuccess: (updated) => {
      queryClient.setQueryData(databaseKeys.detail(updated.name), updated)
      invalidateDatabaseList(queryClient)
    },
  })
}

export function useStartDatabase() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: startDatabase,
    onSuccess: (updated) => {
      queryClient.setQueryData(databaseKeys.detail(updated.name), updated)
      invalidateDatabaseList(queryClient)
    },
  })
}

export function useRestartDatabase() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: restartDatabase,
    onSuccess: (updated) => {
      queryClient.setQueryData(databaseKeys.detail(updated.name), updated)
      invalidateDatabaseList(queryClient)
    },
  })
}

// PUT /api/v1/databases/{name}/node (internal/api/databases.go's
// handleSetDatabaseNode), the database counterpart to queries/apps.ts's
// setAppNode/useSetAppNode: same AbilityRoot gating, same empty-string-
// means-local-node convention.
export async function setDatabaseNode(
  name: string,
  nodeId: string,
): Promise<DatabaseResource> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/node`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ node_id: nodeId }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `set database node failed: ${res.status}`),
    )
  }
  return (await res.json()) as DatabaseResource
}

export function useSetDatabaseNode() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ name, nodeId }: { name: string; nodeId: string }) =>
      setDatabaseNode(name, nodeId),
    onSuccess: (updated) => {
      queryClient.setQueryData(databaseKeys.detail(updated.name), updated)
      invalidateDatabaseList(queryClient)
    },
  })
}

// PUT /api/v1/databases/{name}/project (internal/api/databases.go's
// handleSetDatabaseProject): the only way an existing database's
// project assignment changes, the project-kind counterpart to
// setDatabaseNode above.
export async function setDatabaseProject(
  name: string,
  projectId: string,
): Promise<DatabaseResource> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/project`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ project_id: projectId }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `set database project failed: ${res.status}`),
    )
  }
  return (await res.json()) as DatabaseResource
}

export function useSetDatabaseProject() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ name, projectId }: { name: string; projectId: string }) =>
      setDatabaseProject(name, projectId),
    onSuccess: (updated) => {
      queryClient.setQueryData(databaseKeys.detail(updated.name), updated)
      invalidateDatabaseList(queryClient)
    },
  })
}

// Response shape for PUT/DELETE /api/v1/databases/{name}/public-access
// (internal/api/database_public_access.go's databasePublicAccessResource):
// only the three fields that endpoint actually changes, not the full
// DatabaseResource, mirroring that handler's own "deliberately its own
// small type" reasoning.
export interface DatabasePublicAccessResource {
  database_name: string
  publicly_accessible: boolean
  public_port?: number
  // bind_address: see internal/api's databasePublicAccessResource's own
  // BindAddress field doc comment for what this holds ("private",
  // "public", or a literal IP).
  bind_address?: string
}

// PUT /api/v1/databases/{name}/public-access. port omitted or 0 means
// "auto-assign the next free port" (store.SetDatabasePublicAccess's own
// default); a specific port is validated server-side against the
// 1024-65535 range and the control plane's own reserved ports before
// being persisted. bindAddress omitted means the control plane's own
// default ("private", loopback only); "public" is an explicit opt-in.
export async function setDatabasePublicAccess(
  name: string,
  port?: number,
  bindAddress?: string,
): Promise<DatabasePublicAccessResource> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/public-access`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        ...(port ? { port } : {}),
        ...(bindAddress ? { bind_address: bindAddress } : {}),
      }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `set database public access failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as DatabasePublicAccessResource
}

// On success, patches the cached DatabaseResource directly (the same
// "don't wait on a refetch" reasoning useSetDatabaseNode already
// follows) rather than replacing it wholesale: the PUT response only
// carries the four public-access fields, not the full resource shape.
export function useSetDatabasePublicAccess() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({
      name,
      port,
      bindAddress,
    }: {
      name: string
      port?: number
      bindAddress?: string
    }) => setDatabasePublicAccess(name, port, bindAddress),
    onSuccess: (result) => {
      queryClient.setQueryData(
        databaseKeys.detail(result.database_name),
        (existing: DatabaseResource | undefined) =>
          existing && {
            ...existing,
            publicly_accessible: result.publicly_accessible,
            public_port: result.public_port,
            public_bind_address: result.bind_address,
          },
      )
      void queryClient.invalidateQueries({
        queryKey: databaseKeys.detail(result.database_name),
      })
    },
  })
}

// DELETE /api/v1/databases/{name}/public-access
// (handleClearDatabasePublicAccess): returns the database to
// internal-network-only. 204, no body, so the cache is patched directly
// from the name this mutation was called with rather than a server
// response.
export async function clearDatabasePublicAccess(name: string): Promise<void> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/public-access`,
    { method: 'DELETE' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `clear database public access failed: ${res.status}`,
      ),
    )
  }
}

export function useClearDatabasePublicAccess() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (name: string) => clearDatabasePublicAccess(name),
    onSuccess: (_data, name) => {
      queryClient.setQueryData(
        databaseKeys.detail(name),
        (existing: DatabaseResource | undefined) =>
          existing && {
            ...existing,
            publicly_accessible: false,
            public_port: undefined,
            public_bind_address: undefined,
          },
      )
      void queryClient.invalidateQueries({
        queryKey: databaseKeys.detail(name),
      })
    },
  })
}

// PUT /api/v1/databases/{name}/resources
// (internal/api/databases.go's handleSetDatabaseResources): the database
// counterpart to queries/apps.ts's useUpdateApp for its own `resources`
// field, but as a dedicated route rather than a general replace, since
// databases have no PUT /databases/{name} (see handleSetDatabaseResources'
// own doc comment on the backend). resources: null clears a
// previously-set limit, matching setDatabaseBackupSchedule's own
// clear-by-explicit-empty-value convention.
export async function setDatabaseResources(
  name: string,
  resources: ServiceResources | null,
): Promise<DatabaseResource> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/resources`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ resources }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `set database resources failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as DatabaseResource
}

export function useSetDatabaseResources() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: ({
      name,
      resources,
    }: {
      name: string
      resources: ServiceResources | null
    }) => setDatabaseResources(name, resources),
    onSuccess: (updated) => {
      queryClient.setQueryData(databaseKeys.detail(updated.name), updated)
      invalidateDatabaseList(queryClient)
    },
  })
}

// PUT /api/v1/databases/{name}/version: minor or patch image change over the
// same data volume; the API answers 409 with the reason for a major change.
export async function setDatabaseVersion(
  name: string,
  version: string,
  dropIncompatibleParams = false,
): Promise<DatabaseResource> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/version`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        version,
        ...(dropIncompatibleParams ? { drop_incompatible_params: true } : {}),
      }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `set database version failed: ${res.status}`),
    )
  }
  return (await res.json()) as DatabaseResource
}

export function useSetDatabaseVersion() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: ({
      name,
      version,
      dropIncompatibleParams,
    }: {
      name: string
      version: string
      dropIncompatibleParams?: boolean
    }) => setDatabaseVersion(name, version, dropIncompatibleParams),
    onSuccess: (updated) => {
      queryClient.setQueryData(databaseKeys.detail(updated.name), updated)
      invalidateDatabaseList(queryClient)
    },
  })
}

// BackupScheduleResource mirrors internal/api's backupScheduleResource
// (internal/api/backups.go): PUT/DELETE only ever touch these three
// fields, never the full database resource.
export interface BackupScheduleResource {
  database_name: string
  target_id?: string
  schedule?: string
  retain?: number
  retain_days?: number
  timezone?: string
}

export interface SetDatabaseBackupScheduleRequest {
  name: string
  targetId: string
  schedule: string
  retain: number
  retainDays: number
  timezone?: string
}

// PUT /api/v1/databases/{name}/backup-schedule
// (handleSetBackupSchedule). 400 means an invalid cron expression or a
// missing target_id; 404 means the database or target itself is gone.
export async function setDatabaseBackupSchedule({
  name,
  targetId,
  schedule,
  retain,
  retainDays,
  timezone,
}: SetDatabaseBackupScheduleRequest): Promise<BackupScheduleResource> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/backup-schedule`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        target_id: targetId,
        schedule,
        retain,
        retain_days: retainDays,
        timezone,
      }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `set backup schedule failed: ${res.status}`),
    )
  }
  return (await res.json()) as BackupScheduleResource
}

// Patches the cached DatabaseResource directly, the same "PUT response
// only carries a few fields, not the full resource" reasoning
// useSetDatabasePublicAccess already follows.
export function useSetDatabaseBackupSchedule() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: setDatabaseBackupSchedule,
    onSuccess: (result) => {
      queryClient.setQueryData(
        databaseKeys.detail(result.database_name),
        (existing: DatabaseResource | undefined) =>
          existing && {
            ...existing,
            backup_target_id: result.target_id,
            backup_schedule: result.schedule,
            backup_retain: result.retain,
            backup_retain_days: result.retain_days,
            backup_timezone: result.timezone,
          },
      )
      void queryClient.invalidateQueries({
        queryKey: databaseKeys.detail(result.database_name),
      })
    },
  })
}

// DELETE /api/v1/databases/{name}/backup-schedule
// (handleClearBackupSchedule): 204, no body, so the cache is patched
// directly from the name this mutation was called with, mirroring
// useClearDatabasePublicAccess exactly.
export async function clearDatabaseBackupSchedule(name: string): Promise<void> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/backup-schedule`,
    { method: 'DELETE' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `clear backup schedule failed: ${res.status}`,
      ),
    )
  }
}

export function useClearDatabaseBackupSchedule() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (name: string) => clearDatabaseBackupSchedule(name),
    onSuccess: (_data, name) => {
      queryClient.setQueryData(
        databaseKeys.detail(name),
        (existing: DatabaseResource | undefined) =>
          existing && {
            ...existing,
            backup_target_id: undefined,
            backup_schedule: undefined,
            backup_retain: undefined,
            backup_retain_days: undefined,
          },
      )
      void queryClient.invalidateQueries({
        queryKey: databaseKeys.detail(name),
      })
    },
  })
}

// rev: e1d4796e6972
