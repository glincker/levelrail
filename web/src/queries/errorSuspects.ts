// /api/v1/apps/{name}/errors/{fingerprint}/suspects (internal/api/errors_suspects.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { errorKeys } from './errorTracking'

export interface SuspectDeploy {
  deploy_id: string
  image: string
  commit_sha?: string
  live_at: string
  live: boolean
}

export interface SuspectCommit {
  sha: string
  summary: string
  author?: string
  authored_at: string
  url?: string
  // The commit changes a file in the stack trace.
  likely: boolean
  files?: string[]
}

export interface ErrorSuspects {
  fingerprint: string
  first_seen: string
  matched_by?: 'release' | 'time'
  deploy?: SuspectDeploy
  previous?: SuspectDeploy
  commits: SuspectCommit[]
  commits_total: number
  stack_files: string[]
  notes: { code: string; message: string }[]
  markdown: string
}

// Each read asks the git provider about several commits, so reuse it while the page is open.
const SUSPECTS_STALE_MS = 5 * 60_000

export function useErrorSuspects(app: string, fingerprint: string) {
  return useQuery({
    queryKey: [...errorKeys.detail(app, fingerprint), 'suspects'] as const,
    staleTime: SUSPECTS_STALE_MS,
    refetchOnWindowFocus: false,
    queryFn: async ({ signal }) => {
      return apiRequest<ErrorSuspects>(
        `/api/v1/apps/${encodeURIComponent(app)}/errors/${encodeURIComponent(fingerprint)}/suspects`,
        { fallbackMessage: 'find likely cause failed', signal },
      )
    },
  })
}
