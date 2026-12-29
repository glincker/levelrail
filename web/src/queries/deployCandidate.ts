// /api/v1/apps/{name}/candidate: a new version of an app that runs beside the live one on
// a private address until it is made live, discarded or expires.
import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import type { TriggerDeployResult } from './deploys'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export type CandidateStatus =
  'building' | 'starting' | 'ready' | 'failed' | 'removing'

export interface DeployCandidate {
  id: string
  status: CandidateStatus
  reason?: string
  url: string
  image?: string
  ref?: string
  commit_sha?: string
  service: string
  deploy_id?: string
  created_by?: string
  created_at: string
  expires_at: string
}

/** One service of a repository that deploys several; each has its own trial. */
export interface CandidateService {
  name: string
  service: string
  from_git: boolean
  active: boolean
  reason?: string
}

export interface DeployCandidateState {
  app: string
  available: boolean
  unavailable_reason?: string
  can_build: boolean
  has_init_or_sidecars?: boolean
  /** A static site is built from Git, never from an image. */
  static?: boolean
  services?: CandidateService[] | null
  candidate?: DeployCandidate
  notes: string[]
}

export interface StartCandidateInput {
  image?: string
  ref?: string
  with_init_and_sidecars?: boolean
}

const POLL_MS = 3000

const candidateKey = (app: string) =>
  [...appKeys.detail(app), 'candidate'] as const

const candidateUrl = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/candidate`

async function send<T>(url: string, what: string, init?: RequestInit) {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

const post = (body: unknown): RequestInit => ({
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
})

const MOVING: ReadonlySet<CandidateStatus> = new Set([
  'building',
  'starting',
  'removing',
])

export function deployCandidateQueryOptions(app: string) {
  return queryOptions({
    queryKey: candidateKey(app),
    queryFn: ({ signal }) =>
      send<DeployCandidateState>(candidateUrl(app), 'read version on trial', {
        signal: readSignal(signal),
      }),
    retry: false,
    // Only while something is on its way; a settled card stays quiet.
    refetchInterval: (query) => {
      const status = query.state.data?.candidate?.status
      return status && MOVING.has(status) ? POLL_MS : false
    },
  })
}

// listedOn is the app whose card lists the services, so its picker shows the change too.
export function useStartCandidate(app: string, listedOn = app) {
  return useApiMutation({
    // The dialogs show the error themselves.
    meta: { errorToast: false },
    fn: (input: StartCandidateInput) =>
      send<DeployCandidateState>(
        candidateUrl(app),
        'start version on trial',
        post(input),
      ),
    invalidate: [candidateKey(app), candidateKey(listedOn)],
  })
}

export function usePromoteCandidate(app: string, listedOn = app) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: () =>
      send<TriggerDeployResult>(
        `${candidateUrl(app)}/promote`,
        'make version live',
        post({ confirm: true }),
      ),
    // The prefix covers the candidate, the app and its deploys.
    invalidate: [appKeys.detail(app), candidateKey(listedOn)],
  })
}

export function useDiscardCandidate(app: string, listedOn = app) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: () =>
      send<DeployCandidateState>(
        candidateUrl(app),
        'discard version on trial',
        { method: 'DELETE' },
      ),
    invalidate: [candidateKey(app), candidateKey(listedOn)],
  })
}
