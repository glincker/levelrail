// Fetchers and hooks for the database viewer routes
// (internal/api/database_viewer*.go). Row data is sensitive, so none of
// these are cached beyond the session's own query cache lifetime.

import {
  keepPreviousData,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { databaseKeys } from './databases'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useInvalidatingMutation } from '../lib/useInvalidatingMutation'
import type {
  DbPage,
  DbPageParams,
  DbQueryHistoryEntry,
  DbQueryResponse,
  DbQueryWatch,
  DbSavedQuery,
  QueryWatchCondition,
  DbStatementAuditList,
  DbSchemaResponse,
  DbStructure,
  ExplorerCapabilities,
  RedisInfo,
  RedisScan,
  RedisSlowlog,
  RedisValue,
} from '../types/databaseViewer'
import { readSignal } from '../lib/apiRequest'

const base = (name: string) => `/api/v1/databases/${encodeURIComponent(name)}`

export const databaseViewerKeys = {
  capabilities: (name: string) =>
    [...databaseKeys.detail(name), 'viewer', 'capabilities'] as const,
  all: (name: string) => [...databaseKeys.detail(name), 'viewer'] as const,
  schema: (name: string) =>
    [...databaseViewerKeys.all(name), 'schema'] as const,
  structure: (name: string, schema: string, table: string) =>
    [...databaseViewerKeys.all(name), 'structure', schema, table] as const,
  page: (name: string, p: DbPageParams) =>
    [...databaseViewerKeys.all(name), 'page', p] as const,
  keys: (name: string, pattern: string) =>
    [...databaseViewerKeys.all(name), 'keys', pattern] as const,
  key: (name: string, key: string) =>
    [...databaseViewerKeys.all(name), 'key', key] as const,
  history: (name: string) =>
    [...databaseViewerKeys.all(name), 'history'] as const,
  saved: (name: string) => [...databaseViewerKeys.all(name), 'saved'] as const,
  watches: (name: string) =>
    [...databaseViewerKeys.all(name), 'watches'] as const,
  audit: (name: string, limit: number) =>
    [...databaseViewerKeys.all(name), 'audit', limit] as const,
}

async function request<T>(
  url: string,
  init: RequestInit | undefined,
  fallback: string,
): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, fallback))
  }
  if (res.status === 204) {
    return undefined as T
  }
  return (await res.json()) as T
}

function postJson(body: unknown): RequestInit {
  return {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

export function useDatabaseSchema(name: string, enabled: boolean) {
  return useQuery(
    queryOptions({
      queryKey: databaseViewerKeys.schema(name),
      queryFn: ({ signal }) =>
        request<DbSchemaResponse>(
          `${base(name)}/schema?detail=outline`,
          { signal: readSignal(signal) },
          'schema',
        ),
      enabled,
      staleTime: 0,
    }),
  )
}

// Full schema (columns included) for editor autocomplete; only fetched
// once the editor is first focused.
export function useDatabaseFullSchema(name: string, enabled: boolean) {
  return useQuery(
    queryOptions({
      queryKey: [...databaseViewerKeys.schema(name), 'full'] as const,
      queryFn: ({ signal }) =>
        request<DbSchemaResponse>(
          `${base(name)}/schema`,
          { signal: readSignal(signal) },
          'schema',
        ),
      enabled,
      staleTime: 60_000,
    }),
  )
}

// Columns, indexes, keys and DDL of one table, fetched when it is opened
// so a large schema never travels as one document.
export function tableStructureQuery(
  name: string,
  schema: string,
  table: string,
  enabled: boolean,
) {
  return queryOptions({
    queryKey: databaseViewerKeys.structure(name, schema, table),
    queryFn: ({ signal }) =>
      request<DbStructure>(
        `${base(name)}/tables/${encodeURIComponent(schema)}/${encodeURIComponent(table)}/structure`,
        { signal: readSignal(signal) },
        'table structure',
      ),
    enabled,
    staleTime: 0,
  })
}

export function useDatabaseTableStructure(
  name: string,
  schema: string,
  table: string,
  enabled: boolean,
) {
  return useQuery(tableStructureQuery(name, schema, table, enabled))
}

export function useDatabaseTablePage(name: string, p: DbPageParams) {
  return useQuery({
    queryKey: databaseViewerKeys.page(name, p),
    queryFn: ({ signal }) => {
      const q = new URLSearchParams({
        limit: String(p.limit),
        offset: String(p.offset),
      })
      if (p.sort) {
        q.set('sort', p.sort)
        q.set('dir', p.desc ? 'desc' : 'asc')
      }
      if (p.filters && p.filters.length > 0) {
        q.set('filters', JSON.stringify(p.filters))
      }
      const path = `${base(name)}/tables/${encodeURIComponent(p.schema)}/${encodeURIComponent(p.table)}/rows?${q.toString()}`
      return request<DbPage>(path, { signal: readSignal(signal) }, 'table rows')
    },
    placeholderData: keepPreviousData,
    staleTime: 0,
  })
}

export interface RunQueryInput {
  name: string
  sql: string
  mode: 'read' | 'write' | 'explain'
  analyze?: boolean
  confirm?: string
}

export function useRunDatabaseQuery() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: ({ name, sql, mode, analyze, confirm }: RunQueryInput) => {
      const path =
        mode === 'write'
          ? `${base(name)}/query/write`
          : mode === 'explain'
            ? `${base(name)}/explain`
            : `${base(name)}/query`
      return request<DbQueryResponse>(
        path,
        postJson({ sql, analyze, confirm }),
        'query failed',
      )
    },
    onSettled: (_data, _err, { name }) => {
      void queryClient.invalidateQueries({
        queryKey: databaseViewerKeys.history(name),
      })
    },
  })
}

export function useQueryHistory(name: string) {
  return useQuery({
    queryKey: databaseViewerKeys.history(name),
    queryFn: ({ signal }) =>
      request<DbQueryHistoryEntry[]>(
        `${base(name)}/query-history`,
        { signal: readSignal(signal) },
        'query history',
      ),
  })
}

export function useClearQueryHistory(name: string) {
  return useInvalidatingMutation({
    mutationFn: () =>
      request<void>(
        `${base(name)}/query-history`,
        { method: 'DELETE' },
        'clear history',
      ),
    invalidate: () => [databaseViewerKeys.history(name)],
  })
}

export function useSavedQueries(name: string) {
  return useQuery({
    queryKey: databaseViewerKeys.saved(name),
    queryFn: ({ signal }) =>
      request<DbSavedQuery[]>(
        `${base(name)}/saved-queries`,
        { signal: readSignal(signal) },
        'saved queries',
      ),
  })
}

export function useSaveQuery(name: string) {
  return useInvalidatingMutation({
    meta: { errorToast: false },
    mutationFn: (input: { name: string; sql: string }) =>
      request<DbSavedQuery>(
        `${base(name)}/saved-queries`,
        postJson(input),
        'save query',
      ),
    invalidate: () => [databaseViewerKeys.saved(name)],
  })
}

export function useDeleteSavedQuery(name: string) {
  return useInvalidatingMutation({
    mutationFn: (id: string) =>
      request<void>(
        `${base(name)}/saved-queries/${encodeURIComponent(id)}`,
        { method: 'DELETE' },
        'delete saved query',
      ),
    invalidate: () => [databaseViewerKeys.saved(name)],
  })
}

export function useQueryWatches(name: string) {
  return useQuery({
    queryKey: databaseViewerKeys.watches(name),
    queryFn: ({ signal }) =>
      request<DbQueryWatch[]>(
        `${base(name)}/query-watches`,
        { signal: readSignal(signal) },
        'query watches',
      ),
    refetchInterval: 60_000,
  })
}

export function useWatchQuery(name: string) {
  return useInvalidatingMutation({
    meta: { errorToast: false },
    mutationFn: (input: {
      id: string
      interval: string
      condition: QueryWatchCondition
      threshold: number
    }) =>
      request<DbQueryWatch>(
        `${base(name)}/saved-queries/${encodeURIComponent(input.id)}/watch`,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            interval: input.interval,
            condition: input.condition,
            threshold: input.threshold,
          }),
        },
        'watch query',
      ),
    invalidate: () => [databaseViewerKeys.watches(name)],
  })
}

export function useUnwatchQuery(name: string) {
  return useInvalidatingMutation({
    mutationFn: (id: string) =>
      request<void>(
        `${base(name)}/saved-queries/${encodeURIComponent(id)}/watch`,
        { method: 'DELETE' },
        'stop watching query',
      ),
    invalidate: () => [databaseViewerKeys.watches(name)],
  })
}

export const SCAN_DONE_CURSOR = '0'

export function useRedisKeys(name: string, pattern: string) {
  return useInfiniteQuery({
    queryKey: databaseViewerKeys.keys(name, pattern),
    initialPageParam: SCAN_DONE_CURSOR,
    queryFn: ({ signal, pageParam }) => {
      const q = new URLSearchParams({ cursor: pageParam, pattern })
      return request<RedisScan>(
        `${base(name)}/keys?${q.toString()}`,
        { signal: readSignal(signal) },
        'keys',
      )
    },
    getNextPageParam: (last) =>
      last.cursor === SCAN_DONE_CURSOR ? undefined : last.cursor,
    staleTime: 0,
  })
}

export function useRedisKey(name: string, key: string | null) {
  return useQuery({
    queryKey: databaseViewerKeys.key(name, key ?? ''),
    queryFn: ({ signal }) =>
      request<RedisValue>(
        `${base(name)}/key?key=${encodeURIComponent(key ?? '')}`,
        { signal: readSignal(signal) },
        'key',
      ),
    enabled: key !== null,
    staleTime: 0,
  })
}

export function useRedisInfo(name: string, enabled: boolean) {
  return useQuery({
    queryKey: [...databaseViewerKeys.keys(name, ''), 'info'],
    queryFn: ({ signal }) =>
      request<RedisInfo>(
        `${base(name)}/redis/info`,
        { signal: readSignal(signal) },
        'info',
      ),
    enabled,
    staleTime: 0,
  })
}

export function useRedisSlowlog(name: string, enabled: boolean) {
  return useQuery({
    queryKey: [...databaseViewerKeys.keys(name, ''), 'slowlog'],
    queryFn: ({ signal }) =>
      request<RedisSlowlog>(
        `${base(name)}/redis/slowlog`,
        { signal: readSignal(signal) },
        'slowlog',
      ),
    enabled,
    staleTime: 0,
  })
}

export function useExplorerCapabilities(name: string) {
  return useQuery({
    queryKey: databaseViewerKeys.capabilities(name),
    queryFn: ({ signal }) =>
      request<ExplorerCapabilities>(
        `${base(name)}/explorer/capabilities`,
        { signal: readSignal(signal) },
        'capabilities',
      ),
    staleTime: 5 * 60_000,
  })
}

/** Statement audit trail. Root and database admins only, so a 403 or 404 means the caller cannot see it. */
export function useStatementAudit(name: string, limit: number, enabled = true) {
  return useQuery({
    queryKey: databaseViewerKeys.audit(name, limit),
    enabled,
    retry: false,
    queryFn: ({ signal }) =>
      request<DbStatementAuditList>(
        `${base(name)}/audit?limit=${String(limit)}`,
        { signal: readSignal(signal) },
        'statement audit',
      ),
  })
}
