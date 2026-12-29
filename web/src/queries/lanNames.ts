// /api/v1/settings/lan-names (internal/api/lan_names.go).

import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { editAppDomains } from './appEnvironmentDomains'
import { appKeys } from './apps'
import { domainKeys } from './domains'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export type LanNameState =
  | 'off'
  | 'pending'
  | 'unsupported'
  | 'no_network'
  | 'checking'
  | 'answering'
  | 'conflict'

export interface LanNameHeld {
  name: string
  app: string
}

export interface LanName extends LanNameHeld {
  state: LanNameState
  /** Address of the device that already uses the name. */
  holder?: string
  url: string
}

export interface LanNameNetwork {
  interface: string
  address: string
  subnet: string
  error?: string
}

export interface LanNamesStatus {
  enabled: boolean
  new_apps: boolean
  networks: LanNameNetwork[] | null
  names: LanName[] | null
  /** Apps that could get a name. */
  candidates: LanNameHeld[] | null
  /** Apps that cannot get one, because another domain of theirs has an access rule. */
  guarded: LanNameHeld[] | null
}

export type LanNamesAction =
  | { action: 'update'; enabled?: boolean; new_apps?: boolean }
  | { action: 'approve'; names: LanNameHeld[] }
  | { action: 'add'; names: LanNameHeld[] }

const BASE = '/api/v1/settings/lan-names'

export const lanNamesKeys = {
  all: ['lan-names'] as const,
}

async function request(
  path: string,
  init?: RequestInit,
): Promise<LanNamesStatus> {
  const res = await fetch(path, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `local network names failed: ${res.status}`),
    )
  }
  return (await res.json()) as LanNamesStatus
}

const send = (path: string, method: string, body: unknown) =>
  request(path, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })

const approve = (names: LanNameHeld[]) =>
  send(`${BASE}/approve`, 'POST', { names })

export const lanNamesQueryOptions = () =>
  queryOptions({
    queryKey: lanNamesKeys.all,
    queryFn: ({ signal }) => request(BASE, { signal: readSignal(signal) }),
    staleTime: 5_000,
    retry: false,
  })

export function useLanNames(enabled: boolean, refetchMs: number) {
  return useQuery({
    ...lanNamesQueryOptions(),
    enabled,
    refetchInterval: (q) => (q.state.data?.enabled ? refetchMs : false),
  })
}

/** Each name is allowed right after its app got the domain, so a later failure leaves no half done name. */
async function addNames(names: LanNameHeld[]) {
  let status: LanNamesStatus | undefined
  for (const held of names) {
    await editAppDomains(held.app, { add: [held.name], dns: 'off' })
    status = await approve([held])
  }
  return status ?? request(BASE)
}

export function useLanNamesAction() {
  const queryClient = useQueryClient()
  return useApiMutation<LanNamesStatus, LanNamesAction>({
    meta: { errorToast: false },
    invalidate: (vars) =>
      vars.action === 'add' ? [appKeys.all, domainKeys.all] : [],
    fn: (vars) => {
      switch (vars.action) {
        case 'update': {
          const { enabled, new_apps } = vars
          return send(BASE, 'PATCH', { enabled, new_apps })
        }
        case 'approve':
          return approve(vars.names)
        case 'add':
          return addNames(vars.names)
      }
    },
    onSuccess: (data) => {
      queryClient.setQueryData(lanNamesKeys.all, data)
    },
    // Some names may have been added before the one that failed.
    onError: () => {
      void queryClient.invalidateQueries({ queryKey: lanNamesKeys.all })
    },
  })
}

// ref: 50aca35597f2
