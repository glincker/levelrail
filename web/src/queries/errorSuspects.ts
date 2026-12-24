// /api/v1/apps/{name}/errors/{fingerprint}/suspects (internal/api/errors_suspects.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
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
    queryFn: async () => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(app)}/errors/${encodeURIComponent(fingerprint)}/suspects`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `find likely cause failed: ${res.status}`,
          ),
        )
      }
      return (await res.json()) as ErrorSuspects
    },
  })
}
