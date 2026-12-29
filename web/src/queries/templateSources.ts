// Queries and mutations for /api/v1/templates/sources (root only on the server).

import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

const BASE = '/api/v1/templates/sources'

export const TEMPLATE_SOURCES_SETTING = 'templates.sources_enabled'

export const templateSourceKeys = {
  all: ['templates', 'sources'] as const,
  list: () => [...templateSourceKeys.all, 'list'] as const,
  entries: (name: string) =>
    [...templateSourceKeys.all, 'entries', name] as const,
  entry: (source: string, id: string) =>
    [...templateSourceKeys.all, 'entry', source, id] as const,
}

export interface TemplateSource {
  name: string
  git_url: string
  ref?: string
  deploy_key_app?: string
  status: string
  status_detail?: string
  last_sync?: string
  created_at: string
  commit_sha?: string
  templates: number
}

export interface TemplateSourceEntry {
  source: string
  /** Namespaced as source/name. */
  id: string
  name: string
  content_hash?: string
  review?: string
}

export interface TemplateSourceFlag {
  file: 'manifest' | 'compose'
  line: number
  name: string
}

export interface TemplateSourceEntryDetail {
  id: string
  content_hash: string
  review: string
  manifest: string
  compose: string
  flags?: TemplateSourceFlag[]
}

export interface CreateTemplateSourceRequest {
  name: string
  git_url: string
  ref?: string
  deploy_key_app?: string
}

export interface TemplateSourceChanges {
  added: string[]
  changed: string[]
  removed: string[]
}

export interface TemplateSourceSyncOutcome {
  source: TemplateSource
  skipped: string[]
  changes: TemplateSourceChanges
}

async function check(res: Response, what: string): Promise<Response> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return res
}

function post(body?: unknown): RequestInit {
  if (body === undefined) return { method: 'POST' }
  return {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

const sourcePath = (name: string) => `${BASE}/${encodeURIComponent(name)}`

function entryPath(source: string, id: string): string {
  const prefix = `${source}/`
  const short = id.startsWith(prefix) ? id.slice(prefix.length) : id
  return `${sourcePath(source)}/templates/${encodeURIComponent(short)}`
}

async function fetchSources(signal?: AbortSignal): Promise<TemplateSource[]> {
  const res = await check(
    await fetch(BASE, { signal: readSignal(signal) }),
    'fetch template sources',
  )
  return ((await res.json()) as TemplateSource[] | null) ?? []
}

async function fetchEntries(
  name: string,
  signal?: AbortSignal,
): Promise<TemplateSourceEntry[]> {
  const res = await check(
    await fetch(`${sourcePath(name)}/templates`, {
      signal: readSignal(signal),
    }),
    'fetch source templates',
  )
  return ((await res.json()) as TemplateSourceEntry[] | null) ?? []
}

/** Compares content hashes from before and after a sync. */
export function diffEntries(
  before: readonly TemplateSourceEntry[],
  after: readonly TemplateSourceEntry[],
): TemplateSourceChanges {
  const old = new Map(before.map((e) => [e.id, e.content_hash]))
  const now = new Set(after.map((e) => e.id))
  return {
    added: after.filter((e) => !old.has(e.id)).map((e) => e.id),
    changed: after
      .filter((e) => old.has(e.id) && old.get(e.id) !== e.content_hash)
      .map((e) => e.id),
    removed: before.filter((e) => !now.has(e.id)).map((e) => e.id),
  }
}

export function useTemplateSources(enabled: boolean) {
  return useQuery(
    queryOptions({
      queryKey: templateSourceKeys.list(),
      queryFn: ({ signal }) => fetchSources(signal),
      staleTime: 10_000,
      enabled,
    }),
  )
}

export function useTemplateSourceEntries(name: string) {
  return useQuery({
    queryKey: templateSourceKeys.entries(name),
    queryFn: ({ signal }) => fetchEntries(name, signal),
    staleTime: 10_000,
  })
}

// Never served from cache: an approval must cover the text on screen.
export function useTemplateSourceEntry(source: string, id: string) {
  return useQuery({
    queryKey: templateSourceKeys.entry(source, id),
    queryFn: async ({ signal }) => {
      const res = await check(
        await fetch(entryPath(source, id), { signal: readSignal(signal) }),
        'fetch source template',
      )
      return (await res.json()) as TemplateSourceEntryDetail
    },
    staleTime: Infinity,
    gcTime: 0,
  })
}

const LISTS = [
  templateSourceKeys.list(),
  [...templateSourceKeys.all, 'entries'] as const,
]

export function useCreateTemplateSource() {
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: LISTS,
    fn: async (req: CreateTemplateSourceRequest) => {
      const res = await check(
        await fetch(BASE, post(req)),
        'add template source',
      )
      return (await res.json()) as TemplateSource
    },
  })
}

export function useSyncTemplateSource() {
  const queryClient = useQueryClient()
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: LISTS,
    fn: async (name: string): Promise<TemplateSourceSyncOutcome> => {
      const before = await fetchEntries(name)
      const res = await check(
        await fetch(`${sourcePath(name)}/sync`, post()),
        'sync template source',
      )
      const body = (await res.json()) as {
        source: TemplateSource
        skipped: string[] | null
      }
      return {
        source: body.source,
        skipped: body.skipped ?? [],
        changes: diffEntries(before, await fetchEntries(name)),
      }
    },
    // A failed sync still records its reason on the source.
    onError: () => {
      void queryClient.invalidateQueries({
        queryKey: templateSourceKeys.list(),
      })
    },
  })
}

export function useApproveTemplateSourceEntry(source: string) {
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: LISTS,
    fn: async (v: { id: string; contentHash: string }) => {
      await check(
        await fetch(
          `${entryPath(source, v.id)}/approve`,
          post({ content_hash: v.contentHash }),
        ),
        'approve source template',
      )
    },
  })
}

export function useDeleteTemplateSource() {
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: LISTS,
    fn: async (name: string) => {
      await check(
        await fetch(sourcePath(name), { method: 'DELETE' }),
        'remove template source',
      )
    },
  })
}

// ref: c44e47eced38
