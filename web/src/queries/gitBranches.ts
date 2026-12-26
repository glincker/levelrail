// Query-key factory and fetcher for POST /api/v1/git/branches
// (internal/api/git_branches.go's handleListGitBranches): every branch
// name a public git remote advertises, for
// CreateAppFromGitFields.tsx's (via GitBuildSourceFields.tsx) branch
// picker. Kept in its own module, the same "distinct resource, own
// file" reasoning queries/images.ts's own doc comment gives for a
// different app-adjacent-but-not-quite-app-shaped resource.
//
// Unlike useImageTagsOptional (queries/images.ts), a failed lookup here
// is surfaced as a real, distinct error state rather than silently
// degrading to "nothing to suggest": an unreachable or private repo_url
// is very often the caller's own actionable mistake (a typo, a private
// repo they meant to make public first), not a background nicety a
// dashboard failure should paper over.

import { useEffect, useRef, useState } from 'react'
import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export const gitBranchesKeys = {
  list: (repoUrl: string) => ['git-branches', repoUrl] as const,
}

interface GitBranchesResponse {
  branches: string[] | null
  default_branch?: string
}

export interface GitBranches {
  branches: string[]
  defaultBranch: string
}

export async function fetchGitBranches(repoUrl: string): Promise<GitBranches> {
  const res = await fetch('/api/v1/git/branches', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ repo_url: repoUrl }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `list branches failed: ${res.status}`),
    )
  }
  const body = (await res.json()) as GitBranchesResponse | null
  return {
    branches: body?.branches ?? [],
    defaultBranch: body?.default_branch ?? '',
  }
}

export function gitBranchesQueryOptions(repoUrl: string) {
  return queryOptions({
    queryKey: gitBranchesKeys.list(repoUrl),
    queryFn: () => fetchGitBranches(repoUrl),
  })
}

// repoUrl is null until the caller explicitly requests a load (a "Load
// branches" button click sets it, see GitBuildSourceFields.tsx), not
// fired automatically on every keystroke: this endpoint makes a real
// network call against whatever URL it's given, and a URL still being
// typed is very often not yet a valid one to call it with.
export function useGitBranches(repoUrl: string | null) {
  return useQuery({
    ...gitBranchesQueryOptions(repoUrl ?? ''),
    enabled: repoUrl !== null && repoUrl !== '',
    retry: false,
    select: (data) => data.branches,
  })
}

const DEFAULT_BRANCH_DEBOUNCE_MS = 500
const REPO_URL = /^https?:\/\/[^/\s]+\/[^/\s]+\/[^\s]+$/

// Fills an empty branch field with the remote's default once per URL. A typed
// branch is never replaced, and a failed lookup stays silent.
export function usePrefillDefaultBranch({
  enabled,
  repoUrl,
  ref,
  setRef,
}: {
  enabled: boolean
  repoUrl: string
  ref: string
  setRef: (branch: string) => void
}) {
  const [settled, setSettled] = useState<string | null>(null)
  const filled = useRef<{ url: string; branch: string } | null>(null)

  useEffect(() => {
    if (!enabled || !REPO_URL.test(repoUrl)) return
    const timer = setTimeout(() => {
      setSettled(repoUrl)
    }, DEFAULT_BRANCH_DEBOUNCE_MS)
    return () => {
      clearTimeout(timer)
    }
  }, [enabled, repoUrl])

  const url = enabled && settled === repoUrl ? settled : null
  const { data: branch } = useQuery({
    ...gitBranchesQueryOptions(url ?? ''),
    enabled: url !== null,
    retry: false,
    select: (data) => data.defaultBranch,
  })

  useEffect(() => {
    if (url === null || !branch || filled.current?.url === url) return
    // Our own earlier fill for another URL may be replaced, typed text may not.
    if (ref !== '' && ref !== filled.current?.branch) return
    filled.current = { url, branch }
    setRef(branch)
    // setRef is a new closure each render; only a new answer should apply.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [url, branch])
}
