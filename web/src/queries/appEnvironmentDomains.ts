// GET /api/v1/apps/{name}/environment-domains and PATCH
// /api/v1/apps/{name}/domains with an `environment` field
// (internal/api/app_environment_domains.go): one app carrying a domain
// set per environment.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { domainKeys } from './domains'
import type { DomainDnsResult, GoLiveResult } from './goLive'

export interface EnvironmentDomainSet {
  environment_id: string
  name: string
  kind: string
  active: boolean
  domains: string[]
}

// Mirrors internal/api's appEnvironmentDomainsResource.
export interface AppEnvironmentDomains {
  app: string
  active_environment_id?: string
  default_domains: string[]
  routed_domains: string[]
  environments: EnvironmentDomainSet[]
}

export const appEnvironmentDomainKeys = {
  detail: (appName: string) =>
    ['apps', appName, 'environment-domains'] as const,
}

export function appEnvironmentDomainsQueryOptions(appName: string) {
  return queryOptions({
    queryKey: appEnvironmentDomainKeys.detail(appName),
    queryFn: async (): Promise<AppEnvironmentDomains> => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/environment-domains`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `fetch environment domains failed: ${res.status}`,
          ),
        )
      }
      return (await res.json()) as AppEnvironmentDomains
    },
    staleTime: 15_000,
  })
}

export function useAppEnvironmentDomains(appName: string) {
  return useQuery(appEnvironmentDomainsQueryOptions(appName))
}

export interface EditDomainsInput {
  environment?: string
  // set replaces the whole list; it cannot be combined with add or remove.
  set?: string[]
  add?: string[]
  remove?: string[]
  // Automatic DNS: auto (server default), off, or preview.
  dns?: 'auto' | 'off' | 'preview'
  replace?: boolean
  remove_dns?: boolean
}

export interface EditDomainsResult {
  app: string
  domains: string[]
  changed: boolean
  environment_id?: string
  dns_results?: DomainDnsResult[]
  go_live?: GoLiveResult[]
  env_skipped?: string[]
  env_skipped_hidden?: number
  hints?: DomainAddHint[]
}

// Mirrors internal/api's domainAddHint.
export interface DomainAddHint {
  domain: string
  dns?: {
    status: 'ok' | 'mismatch' | 'missing' | 'unknown' | 'wildcard'
    record?: { type: string; name: string; value: string }
  }
  port?: { port: number; source: string; saved: number; matches: boolean }
}

export async function editAppDomains(
  appName: string,
  input: EditDomainsInput,
): Promise<EditDomainsResult> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/domains`,
    {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(input),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `edit domains failed: ${res.status}`),
    )
  }
  return (await res.json()) as EditDomainsResult
}

export function useEditAppDomains(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (input: EditDomainsInput) => editAppDomains(appName, input),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: appEnvironmentDomainKeys.detail(appName),
      })
      void queryClient.invalidateQueries({ queryKey: appKeys.detail(appName) })
      void queryClient.invalidateQueries({ queryKey: appKeys.list() })
      void queryClient.invalidateQueries({ queryKey: domainKeys.all })
    },
  })
}
