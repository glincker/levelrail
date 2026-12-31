// /api/v1/domains/publish, unpublish and published (internal/api/tunnel_publish.go).

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { readCfError } from './cloudflareApi'
import { useApiMutation } from './useApiMutation'
import type { TunnelCheckResult } from './cloudflareTunnel'

export type PublishChangeId =
  'tunnel' | 'route' | 'dns_record' | 'connector' | 'app_domain' | 'certificate'

export interface PublishChange {
  id: PublishChangeId
  action: 'create' | 'keep' | 'replace' | 'start' | 'internal' | 'remove'
  detail?: string
}

export interface PublishResult {
  hostname?: string
  app_id: string
  advice: { recommended: 'tunnel' | 'direct' | ''; reason: string }
  manual?: boolean
  service: string
  /** Where a proxied domain forwards to. */
  target?: string
  tunnel_name?: string
  dry_run: boolean
  changes: PublishChange[]
  needs_confirm?: string[]
  plan_hash?: string
  check_result?: TunnelCheckResult | 'other_server' | 'not_https'
}

export interface PublishInput {
  app_id: string
  hostname?: string
  tunnel_id?: string
  dry_run: boolean
  overwrite?: boolean
  replace_connector?: boolean
  /** From the reviewed dry run; the server refuses when the plan changed since. */
  plan_hash?: string
}

export interface UnpublishInput {
  app_id: string
  hostname: string
  dry_run: boolean
}

export interface PublishedHost {
  hostname: string
  app_id: string
}

export const isPlanChanged = (e: unknown) =>
  e instanceof ApiError && e.code === 'plan_changed'

// Refusals about the hostname itself, where a plain DNS record must not be offered instead.
export const isPublishRefused = (e: unknown): e is ApiError =>
  e instanceof ApiError &&
  (e.code === 'target_refused' || e.code === 'domain_in_use')

export const tunnelPublishKeys = {
  published: (app: string) => ['tunnel-publish', 'published', app] as const,
  advice: (app: string) => ['tunnel-publish', 'advice', app] as const,
  orphans: ['tunnel-publish', 'orphans'] as const,
}

// The step-up dialog needs the error code, so keep the Cloudflare error shape.
async function post(
  path: string,
  input: object,
  signal?: AbortSignal,
): Promise<PublishResult> {
  const res = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
    signal,
  })
  if (!res.ok) throw await readCfError(res, 'tunnel publish request failed')
  return (await res.json()) as PublishResult
}

export function usePublishAdvice(app: string) {
  return useQuery({
    queryKey: tunnelPublishKeys.advice(app),
    queryFn: ({ signal }) =>
      post('/api/v1/domains/publish', { app_id: app, dry_run: true }, signal),
    retry: false,
  })
}

// Dry run for one hostname; fails when no tunnel can serve it.
export function usePublishPreview(
  app: string,
  hostname: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: [...tunnelPublishKeys.advice(app), hostname] as const,
    queryFn: ({ signal }) =>
      post(
        '/api/v1/domains/publish',
        {
          app_id: app,
          hostname,
          dry_run: true,
        },
        signal,
      ),
    enabled,
    retry: false,
  })
}

export function usePublishedHosts(app: string) {
  return useQuery({
    queryKey: tunnelPublishKeys.published(app),
    queryFn: ({ signal }) =>
      apiRequest<{ published: PublishedHost[] }>(
        `/api/v1/domains/published?app_id=${encodeURIComponent(app)}`,
        { signal, fallbackMessage: 'Could not load published hostnames' },
      ),
    retry: false,
  })
}

/** Addresses whose app or domain is gone; needs root, so a refusal just hides them. */
export function useOrphanedHosts() {
  return useQuery({
    queryKey: tunnelPublishKeys.orphans,
    queryFn: ({ signal }) =>
      apiRequest<{ published: PublishedHost[] }>(
        '/api/v1/domains/published?orphaned=true',
        { signal, fallbackMessage: 'Could not load leftover addresses' },
      ),
    retry: false,
  })
}

function appKeys(input: { app_id: string; dry_run: boolean }) {
  return input.dry_run
    ? []
    : [
        tunnelPublishKeys.published(input.app_id),
        tunnelPublishKeys.orphans,
        ['apps'],
      ]
}

// A failed apply can leave parts behind, so errors refresh too.
function useTunnelWrite<T extends PublishInput | UnpublishInput>(path: string) {
  const client = useQueryClient()
  return useApiMutation<PublishResult, T>({
    meta: { errorToast: false },
    fn: (input) => post(path, input),
    invalidate: appKeys,
    onError: (_error, input) => {
      for (const queryKey of appKeys(input)) {
        void client.invalidateQueries({ queryKey })
      }
    },
  })
}

export function usePublishTunnel() {
  return useTunnelWrite<PublishInput>('/api/v1/domains/publish')
}

export function useUnpublishTunnel() {
  return useTunnelWrite<UnpublishInput>('/api/v1/domains/unpublish')
}
