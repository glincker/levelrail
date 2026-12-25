// Hosted Postgres move: POST /api/v1/imports/platform/databases/{name}/hosted/{preflight,run}
// (internal/api/migration_hosted_pg.go). The source URL is a credential, so these are
// plain calls: no query or mutation cache may hold it.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { databaseKeys } from './databases'
import type { DataCopyInfo } from './databaseDataCopy'

const POLL_2000_MS = 2000

export interface HostedImportBody {
  url: string
  writes_frozen: boolean
  allow_large: boolean
  create_missing_roles: boolean
}

export interface HostedCheck {
  id: string
  severity: 'ok' | 'warn' | 'block'
  message: string
  next_action?: string
}

export interface HostedPreflight {
  database: string
  source: string
  blocked: boolean
  target_version: string
  required_bytes: number
  estimate_seconds: number
  checks: HostedCheck[]
  probe: { version: string; tables: number; policy_roles?: string[] }
}

function basePath(name: string): string {
  return `/api/v1/imports/platform/databases/${encodeURIComponent(name)}`
}

async function post<T>(
  url: string,
  body: HostedImportBody,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    signal,
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `hosted import failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function preflightHostedImport(
  name: string,
  body: HostedImportBody,
  signal?: AbortSignal,
): Promise<HostedPreflight> {
  return post(`${basePath(name)}/hosted/preflight`, body, signal)
}

export function runHostedImport(
  name: string,
  body: HostedImportBody,
): Promise<DataCopyInfo> {
  return post(`${basePath(name)}/hosted/run`, body)
}

export function hostedStatusKey(name: string) {
  return [...databaseKeys.detail(name), 'hosted-import'] as const
}

async function fetchStatus(name: string): Promise<DataCopyInfo> {
  const res = await fetch(basePath(name))
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `copy status failed: ${res.status}`),
    )
  }
  return (await res.json()) as DataCopyInfo
}

export function useHostedImportStatus(name: string) {
  return useQuery({
    queryKey: hostedStatusKey(name),
    queryFn: () => fetchStatus(name),
    refetchInterval: (q) =>
      q.state.data?.status === 'copying' ? POLL_2000_MS : false,
  })
}
