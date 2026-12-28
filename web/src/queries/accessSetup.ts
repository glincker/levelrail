// GET/PUT /api/v1/setup/access and POST .../apply (internal/api/access_setup.go):
// how this server is reached, what is missing and the suggested domain settings.
import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { dashboardUrlKey } from './dashboardUrl'
import { domainKeys, ingressSettingsKeys } from './domains'
import { serverAddressKeys, type DnsRecordSuggestion } from './serverAddress'
import { setupGuideKey } from './setupGuide'
import { readSignal } from '../lib/apiRequest'

export type AccessMode = 'ip' | 'domain' | 'tunnel'

export type AccessField =
  'dashboard_url' | 'primary_domain' | 'apps_base_domain'

export interface AccessCheck {
  id: string
  state: 'ok' | 'missing' | 'warn'
  label: string
  detail: string
  action?: string
}

export interface AccessOption {
  mode: AccessMode
  state: 'ready' | 'incomplete' | 'not_set_up'
  checks: AccessCheck[]
  dns_records: DnsRecordSuggestion[]
}

export interface AccessChange {
  field: AccessField
  from: string
  to: string
  why: string
}

export interface AccessSuggestion {
  id: string
  changes: AccessChange[]
  notes: string[]
  dismissed: boolean
}

export interface AccessSetup {
  mode: AccessMode
  mode_source: 'chosen' | 'detected'
  domain: string
  options: AccessOption[]
  current: {
    dashboard_url: string
    primary_domain: string
    apps_base_domain: string
  }
  suggestion: AccessSuggestion | null
}

// Either the reviewed suggestion by id, or explicit field values.
export type AccessApply = Partial<Record<AccessField, string>> & {
  suggestion_id?: string
}

const PATH = '/api/v1/setup/access'

export const accessSetupKey = ['access-setup'] as const

async function read(res: Response, what: string): Promise<AccessSetup> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as AccessSetup
}

function send(url: string, method: string, body: object) {
  return fetch(url, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function accessSetupQueryOptions() {
  return queryOptions({
    queryKey: accessSetupKey,
    queryFn: async ({ signal }) =>
      read(
        await fetch(PATH, { signal: readSignal(signal) }),
        'fetch access setup',
      ),
    staleTime: 30_000,
  })
}

export function useAccessSetup() {
  return useQuery({ ...accessSetupQueryOptions(), retry: false })
}

export function useUpdateAccessSetup() {
  return useApiMutation({
    fn: async (body: {
      mode?: AccessMode
      domain?: string
      dismiss_suggestion?: boolean
    }) => read(await send(PATH, 'PUT', body), 'save access setup'),
    invalidate: [accessSetupKey, setupGuideKey],
  })
}

export function useApplyAccessSetup() {
  const queryClient = useQueryClient()
  return useApiMutation({
    // A refused apply can mean the suggestion moved on, so read it again.
    onError: () => {
      void queryClient.invalidateQueries({ queryKey: accessSetupKey })
    },
    fn: async (fields: AccessApply) =>
      read(
        await send(`${PATH}/apply`, 'POST', { confirm: true, ...fields }),
        'apply access setup',
      ),
    invalidate: [
      accessSetupKey,
      setupGuideKey,
      domainKeys.all,
      ingressSettingsKeys.all,
      dashboardUrlKey,
      serverAddressKeys.all,
    ],
  })
}

// ref: 5aab10704b8f
