import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface AddressEndpoint {
  scheme?: string
  host: string
  port?: number
}

export interface AddressFinding {
  id: string
  app: string
  key: string
  current: AddressEndpoint
  kind: string
  problems: string[]
  severity: 'error' | 'warning' | 'info'
  target?: string
  message: string
  check?: 'ok' | 'failed' | 'not_checked'
  fixable: boolean
  new?: AddressEndpoint
  rule?: { from: string; to: string }
  no_fix?: string
}

export interface AddressList {
  findings: AddressFinding[]
  not_checked: { app: string; key: string }[]
}

export interface AddressFixResult {
  app: string
  dry_run: boolean
  plan_hash: string
  items: {
    finding: AddressFinding
    status:
      | 'planned'
      | 'fixed'
      | 'rebuild_required'
      | 'rebuild_maybe'
      | 'check_again'
      | 'refused'
      | 'failed'
    reason?: string
    command?: string
  }[]
  restarted: boolean
  rebuild_required?: boolean
}

export interface AddressScope {
  app?: string
  project?: string
}

export const appAddressKeys = {
  all: ['appAddresses'] as const,
  list: (scope: AddressScope) =>
    ['appAddresses', scope.app ?? '', scope.project ?? ''] as const,
}

async function call<T>(
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(
    path,
    body === undefined
      ? { signal: readSignal(signal) }
      : {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as T
}

export function addressText(e: AddressEndpoint): string {
  const host = e.host.includes(':') ? `[${e.host}]` : e.host
  const at = e.port ? `${host}:${String(e.port)}` : host
  return e.scheme ? `${e.scheme}://${at}` : at
}

export function useAppAddresses(scope: AddressScope) {
  return useQuery({
    queryKey: appAddressKeys.list(scope),
    queryFn: ({ signal }) => {
      const q = new URLSearchParams({ ...scope }).toString()
      return call<AddressList>(
        `/api/v1/private-networks/addresses${q ? `?${q}` : ''}`,
        undefined,
        signal,
      )
    },
    retry: false,
  })
}

export function useCheckAppAddresses(scope: AddressScope) {
  const qc = useQueryClient()
  return useApiMutation({
    fn: () =>
      call<AddressList>('/api/v1/private-networks/addresses/check', scope),
    invalidate: [],
    onSuccess: (data) => {
      qc.setQueryData(appAddressKeys.list(scope), data)
    },
  })
}

export function useFixAppAddresses() {
  return useApiMutation({
    fn: ({
      app,
      ...req
    }: {
      app: string
      ids: string[]
      dry_run: boolean
      plan_hash?: string
    }) =>
      call<AddressFixResult>(
        `/api/v1/apps/${encodeURIComponent(app)}/addresses/fix`,
        req,
      ),
    invalidate: (req) => (req.dry_run ? [] : [appAddressKeys.all, appKeys.all]),
    invalidateOnError: (req) =>
      req.dry_run ? [] : [appAddressKeys.all, appKeys.all],
  })
}

// ref: 8ed5e98d75df
