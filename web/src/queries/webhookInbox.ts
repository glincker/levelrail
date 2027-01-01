import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export const INBOX_MODES = [
  'github',
  'timestamped',
  'stripe',
  'slack',
  'gitlab',
  'standard-webhooks',
] as const
export type InboxMode = (typeof INBOX_MODES)[number]

// Matches internal/api's webhookInboxHookResource.
export interface InboxHook {
  id: string
  name: string
  mode: InboxMode
  target_path: string
  enabled: boolean
  created_at: string
  url_path?: string
  last_refusal?: InboxRefusal
}

export interface InboxRefusal {
  reason: string
  count: number
  at: string
}

export interface InboxTestResult {
  delivered: boolean
  status_code?: number
  error?: string
}

export interface InboxDelivery {
  id: string
  status: string
  size: number
  attempts: number
  last_status?: number
  last_error?: string
  received_at: string
  delivered_at?: string
  headers?: Record<string, string[]>
  body?: string
  binary?: boolean
}

export interface NewInboxHook {
  name: string
  mode: InboxMode
  target_path: string
  secret: string
}

const hooksKey = (app: string) => ['webhook-inbox', app] as const
const deliveriesKey = (app: string, hook: string) =>
  ['webhook-inbox', app, hook, 'deliveries'] as const
const base = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}/inbox`

export const webhookInboxQueryOptions = (app: string) =>
  queryOptions({
    queryKey: hooksKey(app),
    queryFn: ({ signal }) =>
      apiRequest<InboxHook[]>(base(app), {
        signal,
        fallbackMessage: 'fetch inbox hooks failed',
      }),
  })

export function useInboxHooks(app: string) {
  return useQuery(webhookInboxQueryOptions(app))
}

export function useCreateInboxHook(app: string) {
  return useApiMutation({
    fn: (hook: NewInboxHook) =>
      apiRequest<InboxHook>(base(app), {
        method: 'POST',
        body: hook,
        fallbackMessage: 'create inbox hook failed',
      }),
    invalidate: [hooksKey(app)],
    // The response carries the address and must not linger in the cache.
    gcTime: 0,
  })
}

export function useSetInboxHookEnabled(app: string) {
  return useApiMutation({
    fn: (v: { id: string; enabled: boolean }) =>
      apiRequest<InboxHook>(`${base(app)}/${encodeURIComponent(v.id)}`, {
        method: 'PUT',
        body: { enabled: v.enabled },
        fallbackMessage: 'update inbox hook failed',
      }),
    invalidate: [hooksKey(app)],
  })
}

export function useSetInboxHookPath(app: string) {
  return useApiMutation({
    fn: (v: { id: string; targetPath: string }) =>
      apiRequest<InboxHook>(`${base(app)}/${encodeURIComponent(v.id)}`, {
        method: 'PUT',
        body: { target_path: v.targetPath },
        fallbackMessage: 'update inbox path failed',
      }),
    invalidate: [hooksKey(app)],
  })
}

export function useTestInboxHook(app: string) {
  return useApiMutation({
    fn: (id: string) =>
      apiRequest<InboxTestResult>(
        `${base(app)}/${encodeURIComponent(id)}/test`,
        { method: 'POST', fallbackMessage: 'test send failed' },
      ),
    // A test send adds a delivery, which the hook card counts.
    invalidate: [hooksKey(app)],
  })
}

export function useSetInboxHookSecret(app: string) {
  return useApiMutation({
    fn: (v: { id: string; secret: string }) =>
      apiRequest<InboxHook>(`${base(app)}/${encodeURIComponent(v.id)}`, {
        method: 'PUT',
        body: { secret: v.secret },
        fallbackMessage: 'update inbox secret failed',
      }),
    invalidate: [hooksKey(app)],
    gcTime: 0,
  })
}

export function useDeleteInboxHook(app: string) {
  return useApiMutation({
    fn: (id: string) =>
      apiRequest<void>(`${base(app)}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'delete inbox hook failed',
      }),
    invalidate: [hooksKey(app)],
  })
}

export function useInboxDeliveries(app: string, hook: string) {
  return useQuery({
    queryKey: deliveriesKey(app, hook),
    queryFn: ({ signal }) =>
      apiRequest<InboxDelivery[]>(
        `${base(app)}/${encodeURIComponent(hook)}/deliveries`,
        { signal, fallbackMessage: 'fetch deliveries failed' },
      ),
  })
}

export function useInboxDelivery(app: string, hook: string, id: string) {
  return useQuery({
    queryKey: [...deliveriesKey(app, hook), id],
    queryFn: ({ signal }) =>
      apiRequest<InboxDelivery>(
        `${base(app)}/${encodeURIComponent(hook)}/deliveries/${encodeURIComponent(id)}`,
        { signal, fallbackMessage: 'fetch delivery failed' },
      ),
    gcTime: 0,
  })
}

export function useReplayInboxDelivery(app: string, hook: string) {
  return useApiMutation({
    fn: (id: string) =>
      apiRequest<InboxDelivery>(
        `${base(app)}/${encodeURIComponent(hook)}/deliveries/${encodeURIComponent(id)}/replay`,
        { method: 'POST', fallbackMessage: 'replay failed' },
      ),
    invalidate: [deliveriesKey(app, hook)],
  })
}

// ref: 5a040fa2f4ea
