import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'
import { pluginKeys } from './plugins'
import { methodSignal } from '../lib/apiRequest'

export type MarketplaceErrorKind =
  '' | 'fetch' | 'signature' | 'format' | 'replay' | 'too_large'

// Matches internal/plugin's CatalogEntry.
export interface MarketplaceEntry {
  id: string
  name: string
  publisher: string
  publisher_key_id: string
  publisher_key_name: string
  version: string
  summary: string
  categories: string[]
  icon: string
  abilities: string[]
  outbound_hosts: string[]
  digest: string
  changelog: string
  min_version: string
  source_id: string
  source_name: string
  verified: boolean
  key_trusted: boolean
  installed: boolean
  installed_version: string
  update_available: boolean
  compatible: boolean
}

// Matches internal/plugin's SourceStatus.
export interface MarketplaceSource {
  id: string
  name: string
  url: string
  root_key_id: string
  builtin: boolean
  status: 'ok' | 'stale' | 'error'
  error: string
  error_kind: MarketplaceErrorKind
  sequence: number
  generated_at: string
  fetched_at: string
  plugin_count: number
}

export interface MarketplaceCatalog {
  entries: MarketplaceEntry[]
  sources: MarketplaceSource[]
}

// Matches internal/plugin's MarketPreview.
export interface MarketplacePreview {
  entry: Pick<
    MarketplaceEntry,
    'id' | 'name' | 'publisher' | 'version' | 'summary' | 'icon' | 'changelog'
  > & { abilities: string[]; outbound_hosts: string[]; digest: string }
  source_id: string
  source_name: string
  key_id: string
  key_name: string
  key_trusted: boolean
  action: 'install' | 'upgrade'
  installed_version: string
  added_abilities: string[]
  added_hosts: string[]
  removed_abilities?: string[]
  removed_hosts?: string[]
  effective_hosts?: string[]
  reapproval_required: boolean
}

export interface MarketplaceInstallInput {
  source_id: string
  id: string
  version: string
  digest: string
  abilities: string[]
  trust_key_id?: string
  outbound_hosts?: string[]
}

// Matches internal/plugin's InstallJob.
export interface MarketplaceJob {
  id: string
  plugin_id: string
  version: string
  state:
    | 'queued'
    | 'downloading'
    | 'verifying'
    | 'installing'
    | 'starting'
    | 'ready'
    | 'failed'
    | 'rolled_back'
  steps: {
    name: 'downloading' | 'verifying' | 'installing' | 'starting'
    state: 'pending' | 'running' | 'done' | 'failed' | 'skipped'
    error?: string
  }[]
  error?: string
}

export function jobEnded(job: MarketplaceJob | undefined): boolean {
  return (
    job?.state === 'ready' ||
    job?.state === 'failed' ||
    job?.state === 'rolled_back'
  )
}

export const marketplaceKeys = {
  catalog: ['plugin-marketplace'] as const,
}

const base = '/api/v1/plugin-marketplace'

async function send<T>(
  method: string,
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(path, {
    method,
    cache: 'no-store',
    headers:
      body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: methodSignal(method, signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${method} ${path} failed: ${res.status}`),
    )
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export function marketplaceQueryOptions() {
  return queryOptions({
    queryKey: marketplaceKeys.catalog,
    queryFn: ({ signal }) =>
      send<MarketplaceCatalog>('GET', base, undefined, signal),
    staleTime: 60_000,
  })
}

export function useMarketplace() {
  return useQuery(marketplaceQueryOptions())
}

function useCatalogMutation<TVars, TData>(
  fn: (vars: TVars) => Promise<TData>,
  alsoInvalidate: readonly (readonly string[])[] = [],
) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: fn,
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: marketplaceKeys.catalog })
      for (const queryKey of alsoInvalidate)
        void qc.invalidateQueries({ queryKey })
    },
  })
}

export function useRefreshMarketplace() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (sourceId: string) =>
      send<MarketplaceCatalog>('POST', `${base}/refresh`, {
        source_id: sourceId,
      }),
    onSuccess: (data) => qc.setQueryData(marketplaceKeys.catalog, data),
  })
}

export function useMarketplacePreview() {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (v: { source_id: string; id: string }) =>
      fetchMarketplacePreview(v),
  })
}

export function fetchMarketplacePreview(
  v: { source_id: string; id: string },
  signal?: AbortSignal,
) {
  return send<MarketplacePreview>('POST', `${base}/preview`, v, signal)
}

// The preview writes nothing, so it can be read like a query for the update list.
export function useUpdatePreview(entry: MarketplaceEntry) {
  return useQuery({
    queryKey: [
      ...marketplaceKeys.catalog,
      'preview',
      entry.source_id,
      entry.id,
      entry.version,
    ],
    queryFn: ({ signal }) =>
      fetchMarketplacePreview(
        { source_id: entry.source_id, id: entry.id },
        signal,
      ),
    retry: false,
  })
}

// Installs run as server jobs, so a version that does not start is undone there.
export function useMarketplaceJob() {
  const qc = useQueryClient()
  const start = useMutation({
    meta: { errorToast: false },
    mutationFn: (input: MarketplaceInstallInput) =>
      send<{ id: string }>('POST', '/api/v1/plugins/install-jobs', {
        source: input.source_id,
        plugin_id: input.id,
        version: input.version,
        digest: input.digest,
        abilities: input.abilities,
        trust_key_id: input.trust_key_id,
        outbound_hosts: input.outbound_hosts,
      }),
  })
  const jobId = start.data?.id
  const job = useQuery({
    queryKey: ['plugin-marketplace-job', jobId],
    enabled: jobId !== undefined,
    retry: false,
    queryFn: async ({ signal }) => {
      const view = await send<MarketplaceJob>(
        'GET',
        `/api/v1/plugins/install-jobs/${encodeURIComponent(jobId ?? '')}`,
        undefined,
        signal,
      )
      if (jobEnded(view)) {
        for (const queryKey of [
          marketplaceKeys.catalog,
          pluginKeys.all,
          pluginKeys.keys,
        ])
          void qc.invalidateQueries({ queryKey })
      }
      return view
    },
    refetchInterval: (q) =>
      q.state.status === 'error' || jobEnded(q.state.data)
        ? false
        : pollMs('live'),
  })
  return { start, job }
}

export function useAddMarketplaceSource() {
  return useCatalogMutation(
    (v: { name: string; url: string; root_public_key: string }) =>
      send<MarketplaceSource>('POST', `${base}/sources`, v),
  )
}

export function useRemoveMarketplaceSource() {
  return useCatalogMutation((id: string) =>
    send<void>('DELETE', `${base}/sources/${encodeURIComponent(id)}`),
  )
}
