// Fetchers and hooks for git write-back (internal/api/git_writeback.go):
// browse a repo, read a file, and commit changes to a branch with an optional PR.

import { queryOptions } from '@tanstack/react-query'
import { inlineErrorMeta } from '@/lib/inlineError'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface WritebackTreeEntry {
  path: string
  type: 'file' | 'dir'
  size?: number
  sha?: string
}

export interface WritebackFile {
  path: string
  ref: string
  sha: string
  size: number
  content: string
}

export interface WritebackAuthor {
  author: { name: string; email: string }
  max_files: number
  max_file_bytes: number
  branch_prefix: string
}

export interface WritebackRefusal {
  code: string
  message?: string
  detail?: string
  path?: string
}

export interface WritebackFinding {
  rule_id: string
  path: string
  line: number
  fingerprint: string
}

export interface WritebackChange {
  path: string
  content?: string
  delete?: boolean
}

export interface WritebackCommitBody {
  base: string
  branch: string
  message: string
  changes: WritebackChange[]
  open_pr: boolean
  pr_title: string
  pr_body: string
}

export interface WritebackCommitResult {
  branch: string
  base: string
  commit_sha: string
  commit_url: string
  pull_request?: { number: number; url: string; head: string; base: string }
}

export type WritebackOutcome =
  { kind: 'committed'; result: WritebackCommitResult } | { kind: 'held' }

// A 422: the commit was refused. Findings never carry the matched value.
export class WritebackRefusedError extends ApiError {
  readonly refusals: WritebackRefusal[]
  readonly findings: WritebackFinding[]

  constructor(
    message: string,
    refusals: WritebackRefusal[],
    findings: WritebackFinding[],
  ) {
    super(422, message)
    this.name = 'WritebackRefusedError'
    this.refusals = refusals
    this.findings = findings
  }
}

/** The git host a write-back call means; github needs no query parameters. */
export interface WritebackSource {
  provider:
    'github' | 'gitlab' | 'gitea' | 'forgejo' | 'bitbucket' | 'azure_devops'
  connectionId?: string
}

export const GITHUB_SOURCE: WritebackSource = { provider: 'github' }

export const writebackKeys = {
  all: ['git-writeback'] as const,
  repo: (owner: string, repo: string) =>
    [...writebackKeys.all, owner, repo] as const,
  author: (owner: string, repo: string) =>
    [...writebackKeys.repo(owner, repo), 'author'] as const,
  tree: (
    owner: string,
    repo: string,
    ref: string,
    path: string,
    source: WritebackSource,
  ) => [...writebackKeys.repo(owner, repo), 'tree', ref, path, source] as const,
  file: (
    owner: string,
    repo: string,
    ref: string,
    path: string,
    source: WritebackSource,
  ) => [...writebackKeys.repo(owner, repo), 'file', ref, path, source] as const,
}

function repoBase(owner: string, repo: string): string {
  return `/api/v1/git/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`
}

async function getJSON<T>(
  url: string,
  label: string,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(url, { fallbackMessage: `${label} failed`, signal })
}

function sourceQuery(source: WritebackSource): URLSearchParams {
  const q = new URLSearchParams()
  if (source.provider !== 'github') {
    q.set('provider', source.provider)
    if (source.connectionId) q.set('connection', source.connectionId)
  }
  return q
}

function refQuery(ref: string, path: string, source: WritebackSource): string {
  const q = sourceQuery(source)
  if (ref) q.set('ref', ref)
  if (path) q.set('path', path)
  return q.toString()
}

export function writebackAuthorQueryOptions(owner: string, repo: string) {
  return queryOptions({
    queryKey: writebackKeys.author(owner, repo),
    queryFn: ({ signal }) =>
      getJSON<WritebackAuthor>(
        `${repoBase(owner, repo)}/author`,
        'fetch commit author',
        signal,
      ),
    enabled: owner !== '' && repo !== '',
    retry: false,
  })
}

export function writebackTreeQueryOptions(
  owner: string,
  repo: string,
  ref: string,
  path: string,
  source: WritebackSource = GITHUB_SOURCE,
) {
  return queryOptions({
    queryKey: writebackKeys.tree(owner, repo, ref, path, source),
    queryFn: async ({ signal }) => {
      const body = await getJSON<{ entries: WritebackTreeEntry[] | null }>(
        `${repoBase(owner, repo)}/tree?${refQuery(ref, path, source)}`,
        'fetch repository tree',
        signal,
      )
      return body.entries ?? []
    },
    enabled: owner !== '' && repo !== '',
    retry: false,
  })
}

export function writebackFileQueryOptions(
  owner: string,
  repo: string,
  ref: string,
  path: string,
  source: WritebackSource = GITHUB_SOURCE,
) {
  return queryOptions({
    queryKey: writebackKeys.file(owner, repo, ref, path, source),
    queryFn: ({ signal }) =>
      getJSON<WritebackFile>(
        `${repoBase(owner, repo)}/file?${refQuery(ref, path, source)}`,
        'fetch file',
        signal,
      ),
    enabled: owner !== '' && repo !== '' && path !== '',
    retry: false,
  })
}

export async function postWritebackCommit(
  owner: string,
  repo: string,
  body: WritebackCommitBody,
  source: WritebackSource,
): Promise<WritebackOutcome> {
  const q = sourceQuery(source).toString()
  const url = `${repoBase(owner, repo)}/commits${q ? `?${q}` : ''}`
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (res.status === 202) return { kind: 'held' }
  if (res.status === 422) {
    const data = (await res.json().catch(() => null)) as {
      error?: string
      refusals?: WritebackRefusal[]
      findings?: WritebackFinding[]
    } | null
    throw new WritebackRefusedError(
      data?.error ?? 'commit refused',
      data?.refusals ?? [],
      data?.findings ?? [],
    )
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `commit failed: ${res.status}`),
    )
  }
  return {
    kind: 'committed',
    result: (await res.json()) as WritebackCommitResult,
  }
}

export function useWritebackCommit(
  owner: string,
  repo: string,
  source: WritebackSource,
) {
  return useApiMutation<WritebackOutcome, WritebackCommitBody>({
    fn: (body) => postWritebackCommit(owner, repo, body, source),
    invalidate: () => [writebackKeys.repo(owner, repo)],
    meta: inlineErrorMeta({ inlineError: true }),
  })
}
