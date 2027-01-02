import type { NodeProviderTestResult } from '@/types/nodeProvision'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { pollMs } from '@/lib/pollTier'
import {
  isTerminal,
  parseInstallJob,
  parseInstallStart,
  parseProviderCatalog,
  type InstallJob,
  type ProviderCatalogEntry,
} from '../lib/nodeProviders/catalog'
import { readSignal } from '../lib/apiRequest'
import { SLOW_STALE_MS } from '../lib/queryStale'

// Literal keys keep this module free of the heavier query modules it only invalidates.
const NODE_PROVIDERS_KEY = ['node-providers'] as const
const PLUGINS_KEY = ['plugins'] as const
export const providerCatalogKey = [...NODE_PROVIDERS_KEY, 'catalog'] as const

// Stops a job that never reaches a terminal status instead of polling for ever.
export function installBudgetMs(
  env: Record<string, unknown> = import.meta.env,
): number {
  const raw = Number(env.VITE_PLUGIN_INSTALL_BUDGET_MS)
  return Number.isFinite(raw) && raw >= 10_000 ? raw : 300_000
}

async function failed(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

// enabled lets the palette defer the read until someone types.
export function useProviderCatalog(enabled = true) {
  return useQuery<ProviderCatalogEntry[]>({
    enabled,
    queryKey: providerCatalogKey,
    staleTime: SLOW_STALE_MS,
    queryFn: async ({ signal }) => {
      const res = await fetch('/api/v1/node-providers', {
        signal: readSignal(signal),
      })
      if (!res.ok) return failed(res, 'fetch provider catalog')
      return parseProviderCatalog(await res.json().catch(() => null))
    },
  })
}

export function useStartInstallJob() {
  return useApiMutation<string, string>({
    invalidate: [PLUGINS_KEY],
    fn: async (id) => {
      const res = await fetch('/api/v1/plugins/install-jobs', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id }),
      })
      if (!res.ok) return failed(res, 'start plugin install')
      const jobId = parseInstallStart(await res.json().catch(() => null))
      if (!jobId) throw new ApiError(502, 'install job id missing')
      return jobId
    },
  })
}

// Polls on the live tier and stops at ready, failed, an error, or the env budget.
export function useInstallJob(jobId: string | null, startedAt: number) {
  return useQuery<InstallJob>({
    queryKey: ['plugin-install-jobs', jobId],
    enabled: jobId !== null,
    retry: false,
    queryFn: async ({ signal }) => {
      const res = await fetch(
        `/api/v1/plugins/install-jobs/${encodeURIComponent(jobId ?? '')}`,
        { cache: 'no-store', signal: readSignal(signal) },
      )
      if (!res.ok) return failed(res, 'read plugin install job')
      const job = parseInstallJob(await res.json().catch(() => null))
      if (!job) throw new ApiError(502, 'install job unreadable')
      return job
    },
    refetchInterval: (query) => {
      const job = query.state.data
      if (query.state.status === 'error' || (job && isTerminal(job.status)))
        return false
      return Date.now() - startedAt > installBudgetMs() ? false : pollMs('live')
    },
  })
}

export function useRefreshProviders() {
  const qc = useQueryClient()
  return () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: NODE_PROVIDERS_KEY }),
      qc.invalidateQueries({ queryKey: PLUGINS_KEY }),
    ])
}

// The response is dropped on purpose so no credential echo can sit in the query cache.
export function useSetPluginProviderCredential() {
  return useApiMutation<
    void,
    { provider: string; values: Record<string, string>; mode?: string }
  >({
    invalidate: [NODE_PROVIDERS_KEY],
    meta: { errorToast: false },
    fn: async ({ provider, values, mode }) => {
      const res = await fetch('/api/v1/node-providers', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          provider,

          token: '',
          credentials: values,
          verify: true,
          ...(mode ? { mode } : {}),
        }),
      })
      if (!res.ok) return failed(res, 'save provider credentials')
    },
  })
}

export class CredentialTestTimeoutError extends Error {
  constructor() {
    super('credential test timed out')
    this.name = 'CredentialTestTimeoutError'
  }
}

export const CREDENTIAL_TEST_TIMEOUT_MS = (() => {
  const raw = Number(import.meta.env.VITE_CREDENTIAL_TEST_TIMEOUT_MS)
  return Number.isFinite(raw) && raw > 0 ? raw : 30000
})()

// Tests the typed credentials without storing them; the answer carries no secrets.
// A silent server ends in a timeout error and the caller's signal cancels it, so the panel never hangs.
export function useTestPluginProviderCredential() {
  return useApiMutation<
    NodeProviderTestResult,
    {
      provider: string
      values: Record<string, string>
      mode?: string
      signal?: AbortSignal
    }
  >({
    invalidate: [],
    meta: { errorToast: false },
    fn: async ({ provider, values, mode, signal }) => {
      const ctl = new AbortController()
      let timedOut = false
      const timer = setTimeout(() => {
        timedOut = true
        ctl.abort()
      }, CREDENTIAL_TEST_TIMEOUT_MS)
      const relay = () => ctl.abort()
      signal?.addEventListener('abort', relay)
      try {
        const res = await fetch(
          `/api/v1/node-providers/${encodeURIComponent(provider)}/test`,
          {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            signal: ctl.signal,
            body: JSON.stringify({
              token: '',
              credentials: values,
              ...(mode ? { mode } : {}),
            }),
          },
        )
        if (!res.ok) return await failed(res, 'test provider credentials')
        try {
          return (await res.json()) as NodeProviderTestResult
        } catch {
          throw new Error('the server sent an unreadable answer')
        }
      } catch (e) {
        if (timedOut) throw new CredentialTestTimeoutError()
        throw e
      } finally {
        clearTimeout(timer)
        signal?.removeEventListener('abort', relay)
      }
    },
  })
}

// ref: 0eabd5f575d9
