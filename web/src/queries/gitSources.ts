// Query-key factory and fetchers for the per-app git source resource,
// GET/PUT/DELETE /api/v1/apps/{name}/git-source
// (internal/api/git_sources.go), following the same shared-queryOptions
// pattern queries/databases.ts already establishes.
//
// fetchGitSource throws ApiError(404) when nothing is connected yet, the
// same "every fetcher throws on a non-ok response, callers narrow on
// error.status" convention queries/databases.ts/queries/nodes.ts already
// use: unlike those two, though, 404 here is this resource's normal,
// common steady state (most apps have no git source connected), not an
// exceptional one, so GitSourceCard.tsx uses a plain useQuery (not
// useSuspenseQuery) and narrows on error.status === 404 itself to render
// its "not connected" empty state, rather than letting it fall through
// to a route error boundary.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  GitSourceResource,
  GitSourceSummaryResource,
  SetGitSourceRequest,
} from '../types/gitSource'
import type { RemovalResult } from './removalPlan'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'

export const gitSourceKeys = {
  all: ['git-sources'] as const,
  detail: (name: string) => [...gitSourceKeys.all, 'detail', name] as const,
  summaries: () => [...gitSourceKeys.all, 'summaries'] as const,
}

export async function fetchGitSource(
  name: string,
  signal?: AbortSignal,
): Promise<GitSourceResource> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/git-source`,
    { signal: readSignal(signal) },
  )
  if (res.status === 404) {
    throw new ApiError(404, 'no git source connected for this app')
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch git source failed: ${res.status}`),
    )
  }
  return (await res.json()) as GitSourceResource
}

export function gitSourceQueryOptions(name: string) {
  return queryOptions({
    queryKey: gitSourceKeys.detail(name),
    queryFn: ({ signal }) => fetchGitSource(name, signal),
    // A 404 (not connected yet) is the common case, not a transient
    // failure: retrying it would just burn requests for no benefit, the
    // same reasoning every 404-as-empty-state query in this codebase
    // skips retry for.
    retry: (failureCount, error) => {
      if (error instanceof ApiError && error.status === 404) {
        return false
      }
      return failureCount < 2
    },
  })
}

export function useGitSource(name: string) {
  return useQuery(gitSourceQueryOptions(name))
}

// PUT /api/v1/apps/{name}/git-source: connects a repo the first time
// it's called for an app (201, response includes a one-time
// webhook_secret), or edits the connection on every call after (200, no
// webhook_secret). 501 means no master key is configured on this control
// plane, the same "server configuration gap, not a bad submission"
// shape queries/backupTargets.ts's own createBackupTarget already
// documents for an identical case.
export async function setGitSource(
  name: string,
  req: SetGitSourceRequest,
): Promise<GitSourceResource> {
  return putGitSource(name, '', req)
}

// Changes only the given fields; the server keeps every other stored value
// and connects a new source when there is none.
export async function updateGitSource(
  name: string,
  fields: Partial<SetGitSourceRequest>,
): Promise<GitSourceResource> {
  return putGitSource(name, '?keep_unset=true', fields)
}

async function putGitSource(
  name: string,
  query: string,
  req: Partial<SetGitSourceRequest>,
): Promise<GitSourceResource> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/git-source${query}`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(req),
    },
  )
  if (res.status === 501) {
    throw new ApiError(
      501,
      'Git sources require a master key to be configured on this control plane.',
    )
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `connect git source failed: ${res.status}`),
    )
  }
  return (await res.json()) as GitSourceResource
}

export function useSetGitSource(name: string) {
  const queryClient = useQueryClient()
  return useMutation<GitSourceResource, ApiError, SetGitSourceRequest>({
    mutationFn: (req) => setGitSource(name, req),
    onSuccess: (resource) => {
      queryClient.setQueryData(gitSourceKeys.detail(name), resource)
    },
  })
}

// DELETE /api/v1/apps/{name}/git-source. 204 with no body, or 200 with the
// cleanup results when remove_webhook was asked for.
export async function deleteGitSource(
  name: string,
  removeWebhook = false,
): Promise<RemovalResult[]> {
  const query = removeWebhook ? '?remove_webhook=true' : ''
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/git-source${query}`,
    {
      method: 'DELETE',
    },
  )
  if (res.status === 204) {
    return []
  }
  if (res.status === 200) {
    const body = (await res.json()) as { cleanup?: RemovalResult[] }
    return body.cleanup ?? []
  }
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `disconnect git source failed: ${res.status}`),
  )
}

// POST /api/v1/apps/{name}/git-source/rotate-webhook-secret: mints a
// fresh webhook secret without touching repo_url/branch/build config, the
// narrow alternative to DELETE-then-PUT for an operator who only wants a
// new secret. The response's webhook_secret is populated this one time.
export async function rotateGitSourceWebhookSecret(
  name: string,
  revokeOld = false,
): Promise<GitSourceResource> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/git-source/rotate-webhook-secret`,
    {
      method: 'POST',
      ...(revokeOld
        ? {
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ revoke_old: true }),
          }
        : {}),
    },
  )
  if (res.status === 501) {
    throw new ApiError(
      501,
      'Git sources require a master key to be configured on this control plane.',
    )
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `rotate webhook secret failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as GitSourceResource
}

// POST /api/v1/apps/{name}/git-source/webhook/register: registers the push
// webhook on the provider again and returns the source with the new outcome.
export async function registerGitSourceWebhook(
  name: string,
): Promise<GitSourceResource> {
  return apiRequest<GitSourceResource>(
    `/api/v1/apps/${encodeURIComponent(name)}/git-source/webhook/register`,
    { method: 'POST', fallbackMessage: 'register webhook failed' },
  )
}

export function useRegisterGitSourceWebhook(name: string) {
  const queryClient = useQueryClient()
  return useMutation<GitSourceResource, ApiError, void>({
    mutationFn: () => registerGitSourceWebhook(name),
    onSuccess: (resource) => {
      queryClient.setQueryData(gitSourceKeys.detail(name), resource)
    },
  })
}

export function useRotateGitSourceWebhookSecret(name: string) {
  const queryClient = useQueryClient()
  return useMutation<GitSourceResource, ApiError, boolean | undefined>({
    mutationFn: (revokeOld) => rotateGitSourceWebhookSecret(name, revokeOld),
    // Caches the full response, webhook_secret included, the same as
    // useSetGitSource's own onSuccess does for a fresh connect: it never
    // comes back on a later GET either way (gitSourceResource's own doc
    // comment), so this is only ever read back by the caller that just
    // minted it, for the one render where it shows the secret.
    onSuccess: (resource) => {
      queryClient.setQueryData(gitSourceKeys.detail(name), resource)
    },
  })
}

// Bulk read for the "already running as X" badge, not a per-repo fetch.
export async function fetchGitSourceSummaries(
  signal?: AbortSignal,
): Promise<GitSourceSummaryResource[]> {
  return (
    (await apiRequest<GitSourceSummaryResource[] | null>(
      '/api/v1/apps/git-sources',
      { fallbackMessage: 'fetch git source summaries failed', signal },
    )) ?? []
  )
}

export function gitSourceSummariesQueryOptions() {
  return queryOptions({
    queryKey: gitSourceKeys.summaries(),
    queryFn: ({ signal }) => fetchGitSourceSummaries(signal),
  })
}

// Degrades to "no known running repos" on failure, never blocks the picker.
export function useGitSourceSummariesOptional() {
  return useQuery({ ...gitSourceSummariesQueryOptions(), retry: false })
}

export function useDeleteGitSource(name: string) {
  const queryClient = useQueryClient()
  return useMutation<RemovalResult[], ApiError, boolean>({
    mutationFn: (removeWebhook) => deleteGitSource(name, removeWebhook),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: gitSourceKeys.detail(name),
      })
    },
  })
}
