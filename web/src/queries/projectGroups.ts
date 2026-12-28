// Project groups (folders): GET/POST/PATCH/DELETE under /projects/{id}/groups
// and PUT .../members (internal/api/project_groups.go).

import { queryOptions, useQueries, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { methodSignal } from '../lib/apiRequest'

export type ProjectGroupKind = 'app' | 'database'

export interface ProjectGroupMember {
  kind: ProjectGroupKind
  name: string
}

export interface ProjectGroup {
  id: string
  name: string
  position: number
  members: ProjectGroupMember[]
}

export const projectGroupKeys = {
  all: ['project-groups'] as const,
  list: (projectId: string) => [...projectGroupKeys.all, projectId] as const,
}

function base(projectId: string): string {
  return `/api/v1/projects/${encodeURIComponent(projectId)}/groups`
}

async function send<T>(
  url: string,
  method: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(url, {
    method,
    headers:
      body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: methodSignal(method, signal),
  })
  if (!res.ok) {
    // 409 and 422 carry the server's own cap or conflict wording.
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `project groups failed: ${res.status}`),
    )
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export async function fetchProjectGroups(
  projectId: string,
  signal?: AbortSignal,
): Promise<ProjectGroup[]> {
  const body = await send<{ groups?: ProjectGroup[] | null }>(
    base(projectId),
    'GET',
    undefined,
    signal,
  )
  return body.groups ?? []
}

export function projectGroupsQueryOptions(projectId: string) {
  return queryOptions({
    queryKey: projectGroupKeys.list(projectId),
    queryFn: ({ signal }) => fetchProjectGroups(projectId, signal),
    staleTime: 30_000,
  })
}

export function useProjectGroups(projectId: string, enabled = true) {
  return useQuery({ ...projectGroupsQueryOptions(projectId), enabled })
}

// Groups of several projects at once, keyed by project id; shares the cache
// with useProjectGroups so wall cards and the filter do not double fetch.
export function useProjectsGroups(projectIds: string[], enabled = true) {
  const results = useQueries({
    queries: projectIds.map((id) => ({
      ...projectGroupsQueryOptions(id),
      enabled,
    })),
  })
  const byProject: Record<string, ProjectGroup[]> = {}
  projectIds.forEach((id, i) => {
    byProject[id] = results[i]?.data ?? []
  })
  return byProject
}

export function useCreateProjectGroup(projectId: string) {
  return useApiMutation<ProjectGroup, string>({
    fn: (name) => send<ProjectGroup>(base(projectId), 'POST', { name }),
    invalidate: [projectGroupKeys.list(projectId)],
  })
}

export function useRenameProjectGroup(projectId: string) {
  return useApiMutation<ProjectGroup, { id: string; name: string }>({
    fn: ({ id, name }) =>
      send<ProjectGroup>(
        `${base(projectId)}/${encodeURIComponent(id)}`,
        'PATCH',
        {
          name,
        },
      ),
    invalidate: [projectGroupKeys.list(projectId)],
  })
}

export function useDeleteProjectGroup(projectId: string) {
  return useApiMutation<void, string>({
    fn: (id) =>
      send<void>(`${base(projectId)}/${encodeURIComponent(id)}`, 'DELETE'),
    invalidate: [projectGroupKeys.list(projectId)],
  })
}

// The members call replaces the whole ordered list, and moving a resource out of
// another group happens server side in the same transaction.
export function useSetProjectGroupMembers(projectId: string) {
  return useApiMutation<
    ProjectGroup,
    { id: string; members: ProjectGroupMember[] }
  >({
    fn: ({ id, members }) =>
      send<ProjectGroup>(
        `${base(projectId)}/${encodeURIComponent(id)}/members`,
        'PUT',
        { members },
      ),
    invalidate: [projectGroupKeys.list(projectId)],
  })
}

export function groupOf(
  groups: ProjectGroup[],
  member: ProjectGroupMember,
): ProjectGroup | undefined {
  return groups.find((g) =>
    g.members.some((m) => m.kind === member.kind && m.name === member.name),
  )
}

// ref: a8d0a286aba0
