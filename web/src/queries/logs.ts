// Query-key factory and fetcher for GET /api/v1/apps/{name}/logs
// (internal/api/logs.go): a historical full-text search over already-stored
// log entries. A normal request/response query, unlike the live SSE tail.

import { queryOptions, useQuery } from '@tanstack/react-query'
import type { LogsResponse, LogsResult } from '../types/logs'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import {
  buildLogQuery,
  formatFieldFilter,
  type FieldFilter,
} from '../lib/logFilters'
import { readSignal } from '../lib/apiRequest'

export const logSearchKeys = {
  all: (appName: string) => [...appKeys.detail(appName), 'logs'] as const,
  search: (
    appName: string,
    fromIso: string,
    toIso: string,
    q: string,
    limit: number,
    level: string,
    container: string,
    stream: string,
    fields: string[],
    signature: string,
    order: string,
    collapse: boolean,
  ) =>
    [
      ...logSearchKeys.all(appName),
      fromIso,
      toIso,
      q,
      limit,
      level,
      container,
      stream,
      fields,
      signature,
      order,
      collapse,
    ] as const,
}

export interface LogSearchParams {
  from: Date
  to: Date
  /** Full-text search phrase; empty/omitted means every entry in range. */
  q?: string
  /** Keep only the newest N matches; the response total still counts all. */
  limit?: number
  /** Minimum level (trace, debug, info, warn, error, fatal). */
  level?: string
  /** Container id prefix. */
  container?: string
  stream?: 'stdout' | 'stderr'
  fields?: readonly FieldFilter[]
  /** Keep only lines of one error signature. */
  signature?: string
  /** Best text matches first (bm25); only applies with q. */
  order?: 'relevance'
  /** Fold runs of identical consecutive lines into one entry with a count. */
  collapse?: boolean
}

export async function fetchLogEntries(
  appName: string,
  params: LogSearchParams,
  signal?: AbortSignal,
): Promise<LogsResult> {
  const query = buildLogQuery(params)
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/logs?${query.toString()}`,
    { signal: readSignal(signal) },
  )
  if (res.status === 501) {
    throw new ApiError(501, 'telemetry is not configured on this control plane')
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch logs failed: ${res.status}`),
    )
  }
  const body = (await res.json()) as LogsResponse
  const entries = body.entries ?? []
  return {
    entries,
    total: body.total ?? entries.length,
    containers: body.containers ?? [],
  }
}

export function logSearchQueryOptions(
  appName: string,
  params: LogSearchParams,
) {
  return queryOptions({
    queryKey: logSearchKeys.search(
      appName,
      params.from.toISOString(),
      params.to.toISOString(),
      params.q ?? '',
      params.limit ?? 0,
      params.level ?? '',
      params.container ?? '',
      params.stream ?? '',
      (params.fields ?? []).map(formatFieldFilter),
      params.signature ?? '',
      params.q ? (params.order ?? '') : '',
      params.collapse ?? false,
    ),
    queryFn: ({ signal }) => fetchLogEntries(appName, params, signal),
  })
}

export function useLogSearch(appName: string, params: LogSearchParams) {
  return useQuery(logSearchQueryOptions(appName, params))
}

export function databaseLogDownloadURL(
  databaseName: string,
  params: LogSearchParams,
): string {
  const query = buildLogQuery({ ...params, limit: undefined })
  return `/api/v1/databases/${encodeURIComponent(databaseName)}/logs/download?${query.toString()}`
}

// Same filters as fetchLogEntries but a plain-text attachment, consumed as
// a browser navigation target (<a href download>), not a Query fetcher.
export function logDownloadURL(
  appName: string,
  params: LogSearchParams,
): string {
  const query = buildLogQuery({ ...params, limit: undefined })
  return `/api/v1/apps/${encodeURIComponent(appName)}/logs/download?${query.toString()}`
}
