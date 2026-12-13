import { ApiError, readErrorMessage } from '../lib/apiError'
import type { WritebackCommitResult } from './gitWriteback'

export interface GitExportBody {
  repo: string
  path: string
  drift_only: boolean
  open_pr: boolean
}

export interface GitExportResult {
  path: string
  drift: { state: 'missing' | 'same' | 'differs' | 'unreadable' }
  changed: boolean
  commit?: WritebackCommitResult
}

export async function exportAppToGit(
  app: string,
  body: GitExportBody,
): Promise<GitExportResult> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(app)}/iac/export`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    },
  )
  if (res.status === 202) {
    throw new ApiError(202, 'held')
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `export failed: ${res.status}`),
    )
  }
  return (await res.json()) as GitExportResult
}

// Repo prefill: owner/name from a github.com style remote, empty otherwise.
export function repoFromUrl(url: string | undefined): string {
  const m = /[:/]([^/:]+\/[^/]+?)(?:\.git)?\/?$/.exec(url ?? '')
  return m?.[1] ?? ''
}

// ref: 88344ab84df8
