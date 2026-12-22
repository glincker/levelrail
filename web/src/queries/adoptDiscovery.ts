// Read-only discovery of containers on the control plane's host that are not
// managed here (internal/api/adopt.go). Env values are never sent, only names.

import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'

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

export interface AdoptCandidate {
  id: string
  name: string
  kind: AdoptKind
  containers: AdoptContainer[]
  // Recorded as left running where it is; no app exists for it.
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
}

async function fetchAdoptReport(): Promise<AdoptReport> {
  const res = await fetch('/api/v1/migration/adopt/discovery', {
    credentials: 'same-origin',
  })
  if (!res.ok)
    throw new ApiError(res.status, await readErrorMessage(res, res.statusText))
  return (await res.json()) as AdoptReport
}

export const adoptDiscoveryKey = ['migrate', 'adopt-discovery']

// Records a stack (by stack or container name) as it is; no container is touched.
async function recordInPlace(name: string): Promise<void> {
  const res = await fetch('/api/v1/migration/adopt/in-place', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ apply: true, name }),
  })
  if (!res.ok)
    throw new ApiError(res.status, await readErrorMessage(res, res.statusText))
}

export function useRecordInPlace() {
  return useApiMutation({
    fn: recordInPlace,
    invalidate: [adoptDiscoveryKey],
    meta: { errorToast: false },
  })
}

export function useAdoptDiscovery() {
  return useQuery({
    queryKey: adoptDiscoveryKey,
    queryFn: fetchAdoptReport,
    retry: false,
  })
}

// ref: 747f02309604
