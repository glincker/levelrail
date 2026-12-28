import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { invalidateOneApp } from './apps'
import { databaseKeys } from './databases'

export interface DatabaseLink {
  app: string
  env_var: string
  field: string
  /** Absent from a server that cannot move links in place. */
  kind?: string
}

export interface ReplacedDatabaseLink {
  cross_node?: boolean
  mesh_dns?: boolean
}

export const databaseLinkKeys = {
  list: (database: string) =>
    [...databaseKeys.detail(database), 'links'] as const,
}

function linksUrl(database: string): string {
  return `/api/v1/databases/${encodeURIComponent(database)}/links`
}

export async function fetchDatabaseLinks(
  database: string,
  signal?: AbortSignal,
): Promise<DatabaseLink[]> {
  const body = await apiRequest<{ links: DatabaseLink[] }>(linksUrl(database), {
    fallbackMessage: 'list links failed',
    signal,
  })
  return body.links
}

/** Moves one link from `from` to `to`; the server answers 409 when it no longer points at `from`. */
export function replaceDatabaseLink(
  from: string,
  to: string,
  link: { app: string; envVar: string; field: string },
  signal?: AbortSignal,
): Promise<ReplacedDatabaseLink> {
  return apiRequest<ReplacedDatabaseLink>(linksUrl(to), {
    method: 'POST',
    body: {
      app: link.app,
      env_var: link.envVar,
      field: link.field,
      replaces: from,
    },
    signal,
    fallbackMessage: 'move database link failed',
  })
}

export function databaseLinksQueryOptions(database: string) {
  return queryOptions({
    queryKey: databaseLinkKeys.list(database),
    queryFn: ({ signal }) => fetchDatabaseLinks(database, signal),
    retry: false,
  })
}

export function useDatabaseLinks(database: string) {
  return useQuery(databaseLinksQueryOptions(database))
}

export function useConnectDatabaseApp(database: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async (req: {
      app: string
      envVar?: string
      field?: string
    }): Promise<DatabaseLink> => {
      const out = await apiRequest<{ env_var: string; field: string }>(
        linksUrl(database),
        {
          method: 'POST',
          body: {
            app: req.app,
            env_var: req.envVar,
            field: req.field,
          },
          fallbackMessage: 'connect app failed',
        },
      )
      return { app: req.app, env_var: out.env_var, field: out.field }
    },
    onSuccess: async (link) => {
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: databaseLinkKeys.list(database),
        }),
        invalidateOneApp(queryClient, link.app),
      ])
    },
  })
}
