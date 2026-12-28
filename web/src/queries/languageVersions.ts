// Hooks for the language version routes. Non-suspense: these cards must never
// block the page they sit on.

import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { readSignal } from '../lib/apiRequest'

export type LanguageStatus = 'expired' | 'ending' | 'unknown' | 'supported'

export type LanguageRuntime = {
  product: string
  name: string
  version: string
  cycle: string
  status: LanguageStatus
  ends_on?: string
  expected?: boolean
  at_least?: boolean
  source: string
  where: string
  dates_from: string
  targets: string[]
}

export type LanguageApp = {
  app: string
  status: LanguageStatus
  runtimes: LanguageRuntime[] | null
  notes: string[] | null
}

export type LanguageFleet = {
  items: LanguageApp[] | null
  expired: number
  ending: number
  unknown: number
  checked_on: string
  stale: boolean
  max_pick: number
}

export type LanguageDiffLine = { op: string; text: string; line: number }

export type LanguageChange = {
  product: string
  from: string
  to: string
  major?: boolean
  reason?: string
  repo?: string
  base?: string
  files: { path: string; diff: LanguageDiffLine[] }[] | null
  kept: { path: string; reason: string }[] | null
  images: { from: string; to: string }[] | null
  digest?: string
}

export type LanguageVersion = LanguageApp & {
  checked_on: string
  stale: boolean
  change?: LanguageChange
}

export type LanguagePullRequest = {
  pull_request: { number: number; url: string }
  branch: string
  already_open: boolean
}

const fleetKey = ['language-versions'] as const

export const languageAppKey = (appName: string) =>
  [...appKeys.detail(appName), 'language-version'] as const

async function call<T>(url: string, init?: RequestInit) {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `language version request failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as T
}

const appUrl = (appName: string) =>
  `/api/v1/apps/${encodeURIComponent(appName)}/language-version`

export type LanguageChoice = { product?: string; to?: string }

function appQuery(appName: string, { product = '', to = '' }: LanguageChoice) {
  const params = new URLSearchParams()
  if (product) params.set('product', product)
  if (to) params.set('to', to)
  const query = params.toString()
  return {
    queryKey: [...languageAppKey(appName), product, to] as const,
    queryFn: ({ signal }: { signal: AbortSignal }) =>
      call<LanguageVersion>(appUrl(appName) + (query ? `?${query}` : ''), {
        signal: readSignal(signal),
      }),
    retry: false,
    // Each read may call the git provider.
    staleTime: 60_000,
    refetchOnWindowFocus: false,
  }
}

export function useLanguageVersion(appName: string) {
  return useQuery(appQuery(appName, {}))
}

// Keeps the last answer on screen while another choice loads, so focus stays.
export function useLanguageVersions(
  apps: string[],
  chosen: Record<string, LanguageChoice>,
) {
  const client = useQueryClient()
  return useQueries({
    queries: apps.map((app) => ({
      ...appQuery(app, chosen[app] ?? {}),
      placeholderData: () =>
        client
          .getQueriesData<LanguageVersion>({ queryKey: languageAppKey(app) })
          .find(([, data]) => data)?.[1],
    })),
  })
}

export function useLanguageFleet() {
  return useQuery({
    queryKey: fleetKey,
    queryFn: ({ signal }) =>
      call<LanguageFleet>('/api/v1/updates/language-versions', {
        signal: readSignal(signal),
      }),
    retry: false,
    staleTime: 60_000,
  })
}

// Sends back the digest of the change on screen, so only that change is written.
export function openLanguagePullRequest(
  appName: string,
  change: LanguageChange,
) {
  return call<LanguagePullRequest>(`${appUrl(appName)}/pull-request`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      product: change.product,
      to: change.to,
      digest: change.digest,
    }),
  })
}

// ref: 497b270d18be
