// Read-only discovery of containers on the control plane's host that are not
// managed here (internal/api/adopt.go). Env values are never sent, only names.

import { useQuery } from '@tanstack/react-query'
import { containerKeys } from './containers'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export type AdoptKind = 'app' | 'database' | 'compose_project' | 'unknown'

export interface AdoptNote {
  code: string
  subject?: string
  message: string
}

export interface AdoptContainer {
  id: string
  name: string
  image: string
  state: string
  kind: AdoptKind
  ports: { container_port: number; protocol: string; host_port?: number }[]
  mounts: { type: string; name?: string; source?: string; target: string }[]
  networks: string[]
  restart_policy: string
  env: { name: string; secret: boolean }[]
}

export type AdoptChoice = 'manage' | 'watch' | 'ignore'

export interface AdoptCandidate {
  id: string
  name: string
  kind: AdoptKind
  /** Advice only; an older server sends neither. */
  suggestion?: AdoptChoice
  suggestion_reason?: string
  containers: AdoptContainer[]
  // Already kept as an external app.
  adopted?: boolean
  would_create: {
    type: 'app' | 'database' | 'compose_app'
    name: string
    engine?: string
  }[]
  cannot_carry: AdoptNote[]
  risks: AdoptNote[]
  unknowns: AdoptNote[]
}

export interface AdoptReport {
  candidates: AdoptCandidate[]
  managed_excluded: number
  unreadable?: number
}

async function fetchAdoptReport(signal?: AbortSignal): Promise<AdoptReport> {
  const res = await fetch('/api/v1/migration/adopt/discovery', {
    credentials: 'same-origin',
    signal: readSignal(signal),
  })
  if (!res.ok)
    throw new ApiError(res.status, await readErrorMessage(res, res.statusText))
  return (await res.json()) as AdoptReport
}

interface AdoptInPlaceResponse {
  plan: { records: { name: string }[] }
}

export const adoptDiscoveryKey = ['migrate', 'adopt-discovery']

// Shows a stack as an external app; no container is touched. The candidate ID is never ambiguous.
async function recordInPlace(name: string): Promise<AdoptInPlaceResponse> {
  const res = await fetch('/api/v1/migration/adopt/in-place', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ apply: true, name }),
  })
  if (!res.ok)
    throw new ApiError(res.status, await readErrorMessage(res, res.statusText))
  return (await res.json()) as AdoptInPlaceResponse
}

export function useRecordInPlace() {
  return useApiMutation({
    fn: recordInPlace,
    invalidate: [adoptDiscoveryKey, ['external-apps'], containerKeys.all],
    meta: { errorToast: false },
  })
}

export function useAdoptDiscovery() {
  return useQuery({
    queryKey: adoptDiscoveryKey,
    queryFn: ({ signal }) => fetchAdoptReport(signal),
    retry: false,
  })
}

// ref: 747f02309604
