import { ApiError } from './apiError'
import {
  WritebackRefusedError,
  type WritebackRefusal,
  type WritebackSource,
} from '../queries/gitWriteback'
import type { BrandIconName } from '../components/BrandIcon'

export const WRITEBACK_BRAND: Record<
  WritebackSource['provider'],
  BrandIconName
> = {
  github: 'github',
  gitlab: 'gitlab',
  gitea: 'gitea',
  forgejo: 'forgejo',
  bitbucket: 'bitbucket',
  azure_devops: 'azure-devops',
}

const BRANCH_REFUSAL_CODES = new Set(['bad_branch', 'default_branch'])
const SHORT_ID_LENGTH = 6

/** Branch name prefilled from the server's branch_prefix, unique enough per edit. */
export function defaultBranchName(prefix: string, seed: number): string {
  const short = Math.abs(Math.trunc(seed))
    .toString(36)
    .slice(-SHORT_ID_LENGTH)
    .padStart(SHORT_ID_LENGTH, '0')
  return `${prefix}edit-${short}`
}

export function defaultCommitMessage(path: string): string {
  return path ? `Update ${path}` : ''
}

export type WritebackFailure =
  | { kind: 'needs-app'; message: string }
  | {
      kind: 'refused'
      refusals: WritebackRefusal[]
      findings: WritebackRefusedError['findings']
      branchField: boolean
    }
  | { kind: 'not-found'; message: string }
  | { kind: 'error'; message: string }

/** Maps a failed commit to the one state the page should render for it. */
export function classifyWritebackError(err: unknown): WritebackFailure {
  if (err instanceof WritebackRefusedError) {
    return {
      kind: 'refused',
      refusals: err.refusals,
      findings: err.findings,
      branchField: err.refusals.some((r) => BRANCH_REFUSAL_CODES.has(r.code)),
    }
  }
  if (err instanceof ApiError && err.status === 409) {
    return { kind: 'needs-app', message: err.message }
  }
  if (err instanceof ApiError && err.status === 404) {
    return { kind: 'not-found', message: err.message }
  }
  return {
    kind: 'error',
    message: err instanceof Error ? err.message : String(err),
  }
}

/** nested keeps GitLab subgroups in the owner part. */
export function splitRepo(
  fullName: string,
  nested = false,
): { owner: string; repo: string } | null {
  const parts = fullName.split('/')
  const repo = parts.pop()
  const owner = parts.join('/')
  if (!owner || !repo || parts.some((p) => !p)) return null
  if (!nested && parts.length > 1) return null
  return { owner, repo }
}

export function parentPath(path: string): string {
  const i = path.lastIndexOf('/')
  return i < 0 ? '' : path.slice(0, i)
}
