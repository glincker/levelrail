// GET /api/v1/apps/sleep/overview, and the only server fixes this card will run.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { SleepFix } from './appSleep'

export interface SleepCandidate {
  name: string
  enabled: boolean
  sleeping: boolean
  eligible: boolean
  blocker_codes: string[] | null
  warning_codes?: string[] | null
}

export interface SleepCandidateOverview {
  apps: SleepCandidate[] | null
}

export const sleepCandidatesKey = ['sleep-candidates'] as const

export function useSleepCandidates() {
  return useQuery({
    queryKey: sleepCandidatesKey,
    queryFn: ({ signal }) =>
      apiRequest<SleepCandidateOverview>('/api/v1/apps/sleep/overview', {
        fallbackMessage: 'fetch sleep candidates failed',
        signal,
      }),
  })
}

export type MatchedFix =
  | { kind: 'request'; method: 'PUT'; path: string; body: object }
  | { kind: 'domains' }

function keysAre(body: unknown, keys: string[]): body is object {
  return (
    typeof body === 'object' &&
    body !== null &&
    Object.keys(body).sort().join() === [...keys].sort().join()
  )
}

/** matchSleepFix accepts a server fix only when its method, path and body have a known route shape. */
export function matchSleepFix(app: string, fix: SleepFix): MatchedFix | null {
  const name = encodeURIComponent(app)
  const base = `/api/v1/apps/${name}`
  const body = fix.body as Record<string, unknown> | undefined
  switch (fix.kind) {
    case 'enable_port_wake':
      return fix.method === 'PUT' &&
        fix.path === `${base}/sleep` &&
        keysAre(body, ['idle_minutes', 'port_wake']) &&
        Number.isInteger(body?.idle_minutes) &&
        body?.port_wake === true
        ? { kind: 'request', method: 'PUT', path: fix.path, body }
        : null
    case 'remove_pinned_port':
      return fix.method === 'PUT' &&
        fix.path === `${base}/exposure` &&
        keysAre(body, ['mode']) &&
        body?.mode === 'proxied'
        ? { kind: 'request', method: 'PUT', path: fix.path, body }
        : null
    // A link to a dashboard page, never a request.
    case 'attach_domain':
      return fix.method === 'GET' && fix.path === `/apps/${name}/domains`
        ? { kind: 'domains' }
        : null
    default:
      return null
  }
}

// ref: 948886071aef
