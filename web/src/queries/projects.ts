// Query-key factory and fetchers for the /projects resource
// (internal/api/projects.go), following the same shared-queryOptions
// pattern queries/backupTargets.ts and queries/nodes.ts already
// established: one options object per query, used by both a route
// loader's queryClient.ensureQueryData call and a component's
// useSuspenseQuery/hook call.
//
// A project is a lightweight, non-auth organizational label, not the
// start of a permission system (internal/api/projects.go's own package
// doc comment): create/list/get/delete only, nothing scoped to it.

import { deleteWithCleanup } from '../lib/cascadeDelete'
import type { CascadeDeleteArgs } from '../lib/cascadeDelete'
import type { RemovalResult } from './removalPlan'
import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import type {
  ProjectLifecycleResult,
  ProjectResource,
  ProjectRestartResponse,
} from '../types/projectDetail'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys, fetchApps } from './apps'
import { projectHealth } from '../lib/projectHealth'
import { useApiMutation } from './useApiMutation'
import { databaseKeys } from './databases'

export const projectKeys = {
  all: ['projects'] as const,
  list: () => [...projectKeys.all, 'list'] as const,
  detail: (id: string) => [...projectKeys.all, 'detail', id] as const,
}

// GET /api/v1/projects (handleListProjects), a bare array, no cursor,
// the same "everything in one response" shape appListQueryOptions/
// nodeListQueryOptions already document for their own resources.
export async function fetchProjects(): Promise<ProjectResource[]> {
  const res = await fetch('/api/v1/projects')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch projects failed: ${res.status}`),
    )
  }
  return ((await res.json()) as ProjectResource[] | null) ?? []
}

export function projectListQueryOptions() {
  return queryOptions({
    queryKey: projectKeys.list(),
    queryFn: fetchProjects,
  })
}

// The Projects list route itself: always expected to succeed, matching
// useApp/useNodes' own ordinary-suspense shape.
export function useProjects() {
  return useSuspenseQuery(projectListQueryOptions())
}

// Unscoped app list, so a card's health is not narrowed by the header filters.
export function useProjectHealth(projectId: string) {
  return useQuery({
    queryKey: appKeys.list(),
    queryFn: () => fetchApps(),
    select: (apps) => projectHealth(apps, projectId),
    retry: false,
  })
}

// For call sites that show a project picker as an optional convenience
// inside another flow (the app/database create fields, MoveToProjectDialog):
// not suspense, no retry, mirroring useNodeListOptional's own doc
// comment exactly. A failure here degrades to "no projects to pick
// from" rather than blocking the surrounding form, since project
// assignment is itself always optional.
export function useProjectListOptional() {
  return useQuery({ ...projectListQueryOptions(), retry: false })
}

// GET /api/v1/projects/{id} (handleGetProject), for the project detail
// route.
export async function fetchProject(id: string): Promise<ProjectResource> {
  const res = await fetch(`/api/v1/projects/${encodeURIComponent(id)}`)
  if (res.status === 404) {
    throw new ApiError(404, `project not found: ${id}`)
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch project failed: ${res.status}`),
    )
  }
  return (await res.json()) as ProjectResource
}

export function projectDetailQueryOptions(id: string) {
  return queryOptions({
    queryKey: projectKeys.detail(id),
    queryFn: () => fetchProject(id),
  })
}

export function useProject(id: string) {
  return useSuspenseQuery(projectDetailQueryOptions(id))
}

// POST /api/v1/projects (handleCreateProject). No conflict case: unlike
// createApp/createDatabase, project names are deliberately not unique
// (migrations/0022_projects.sql's own comment), so there is no 409 to
// special-case here.
export async function createProject(name: string): Promise<ProjectResource> {
  const res = await fetch('/api/v1/projects', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `create project failed: ${res.status}`),
    )
  }
  return (await res.json()) as ProjectResource
}

export function useCreateProject() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: createProject,
    onSuccess: (created) => {
      queryClient.setQueryData(projectKeys.detail(created.id), created)
      void queryClient.invalidateQueries({ queryKey: projectKeys.list() })
    },
  })
}

// PATCH /api/v1/projects/{id} (handleRenameProject): display name only.
export async function renameProject(
  id: string,
  name: string,
): Promise<ProjectResource> {
  const res = await fetch(`/api/v1/projects/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `rename project failed: ${res.status}`),
    )
  }
  return (await res.json()) as ProjectResource
}

export function useRenameProject() {
  return useApiMutation<ProjectResource, { id: string; name: string }>({
    fn: ({ id, name }) => renameProject(id, name),
    invalidate: [projectKeys.all],
    meta: { errorToast: false },
  })
}

// DELETE /api/v1/projects/{id} (handleDeleteProject). See that
// handler's own doc comment for the behavior this deliberately relies
// on: every app/database that belonged to this project is left running,
// simply project-less again (the backend's ON DELETE SET NULL foreign
// key), never deleted. Both the apps and databases list/detail caches
// are invalidated here for exactly that reason: their own project_id
// field just changed for every row that belonged to this project, the
// same cross-resource invalidation reasoning useDrainNode already
// applies to its own multi-resource side effect.
export function deleteProject(
  args: CascadeDeleteArgs,
): Promise<RemovalResult[]> {
  return deleteWithCleanup('/api/v1/projects', args, 'delete project failed')
}

// POST /api/v1/projects/{id}/stop and .../start (handleStopProject/
// handleStartProject): suspend or resume every app and database filed
// under the project at once. Both invalidate the apps and databases list
// caches alongside the project's own detail cache, the same
// cross-resource invalidation reasoning useDeleteProject already applies,
// since every member app/database's own suspended state just changed.
async function projectLifecycleAction(
  id: string,
  action: 'stop' | 'start',
  force?: boolean,
): Promise<ProjectLifecycleResult> {
  const query = force ? '?force=true' : ''
  const res = await fetch(
    `/api/v1/projects/${encodeURIComponent(id)}/${action}${query}`,
    { method: 'POST' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${action} project failed: ${res.status}`),
    )
  }
  return (await res.json()) as ProjectLifecycleResult
}

interface ProjectLifecycleVars {
  id: string
  force?: boolean
}

export function stopProject({
  id,
  force,
}: ProjectLifecycleVars): Promise<ProjectLifecycleResult> {
  return projectLifecycleAction(id, 'stop', force)
}

export function startProject({
  id,
}: ProjectLifecycleVars): Promise<ProjectLifecycleResult> {
  return projectLifecycleAction(id, 'start')
}

function useProjectLifecycleMutation(mutationFn: typeof stopProject) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn,
    onSuccess: (_data, { id }) => {
      void queryClient.invalidateQueries({ queryKey: projectKeys.detail(id) })
      void queryClient.invalidateQueries({ queryKey: appKeys.list() })
      void queryClient.invalidateQueries({ queryKey: databaseKeys.list() })
    },
  })
}

export function useStopProject() {
  return useProjectLifecycleMutation(stopProject)
}

export function useStartProject() {
  return useProjectLifecycleMutation(startProject)
}

// POST /api/v1/projects/{id}/restart (handleRestartProject): forces
// every app filed under this project to have its running container
// recreated with no image change, the project-scoped counterpart of
// restartApp (queries/apps.ts). No request body.
export async function restartProject({
  id,
  force,
}: {
  id: string
  force?: boolean
}): Promise<ProjectRestartResponse> {
  const query = force ? '?force=true' : ''
  const res = await fetch(
    `/api/v1/projects/${encodeURIComponent(id)}/restart${query}`,
    {
      method: 'POST',
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `restart project failed: ${res.status}`),
    )
  }
  return (await res.json()) as ProjectRestartResponse
}

// Unlike useRestartApp (which gets a full AppDetail back and can write
// it straight into the cache), this only gets back a list of names, so
// it invalidates the apps list/detail queries instead of writing them,
// the same cross-resource invalidation shape useDeleteProject already
// uses below for its own multi-resource side effect.
export function useRestartProject() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: restartProject,
    onSuccess: (result) => {
      void queryClient.invalidateQueries({ queryKey: appKeys.list() })
      for (const name of result.apps) {
        void queryClient.invalidateQueries({ queryKey: appKeys.detail(name) })
      }
    },
  })
}

export function useDeleteProject() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: deleteProject,
    onSuccess: (_data, { id }) => {
      queryClient.removeQueries({ queryKey: projectKeys.detail(id) })
    },
    // A partial delete (207) rejects but has already removed some members.
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: projectKeys.list() })
      void queryClient.invalidateQueries({ queryKey: appKeys.list() })
      void queryClient.invalidateQueries({ queryKey: databaseKeys.list() })
    },
  })
}

export interface DefaultEnvBackfillResult {
  dry_run: boolean
  environment_name: string
  projects: { project_id: string; name: string; action: string }[] | null
  applied: number
}

async function backfillDefaultEnvironments(
  dryRun: boolean,
): Promise<DefaultEnvBackfillResult> {
  const res = await fetch('/api/v1/projects/default-environments/backfill', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ dry_run: dryRun }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `add default environments: ${res.status}`),
    )
  }
  return (await res.json()) as DefaultEnvBackfillResult
}

export function useDefaultEnvBackfillPreview(enabled: boolean) {
  return useQuery({
    queryKey: [...projectKeys.all, 'default-env-backfill'],
    queryFn: () => backfillDefaultEnvironments(true),
    enabled,
    retry: false,
  })
}

export function useApplyDefaultEnvBackfill() {
  return useApiMutation<DefaultEnvBackfillResult, void>({
    fn: () => backfillDefaultEnvironments(false),
    invalidate: [projectKeys.all],
    meta: { errorToast: false },
  })
}
