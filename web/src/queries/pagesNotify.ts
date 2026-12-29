import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { staticSitesKeys } from './staticSites'
import { useApiMutation } from './useApiMutation'

export type NotifyEvent = 'success' | 'failure'

export interface PagesNotifyChannel {
  target_id: string
  channel_id: string
  enabled: boolean
}

export interface PagesNotify {
  site: string
  enabled: boolean
  events: NotifyEvent[]
  explicit: boolean
  channels: PagesNotifyChannel[]
}

export interface PagesNotifyUpdate {
  enabled?: boolean
  events?: NotifyEvent[]
  channel_id?: string
}

export interface NotifyDraft {
  enabled: boolean
  success: boolean
  failure: boolean
  channelId: string
}

const root = (name: string) =>
  `/api/v1/static-sites/${encodeURIComponent(name)}/notify`

const notifyKey = (name: string) =>
  [...staticSitesKeys.all, 'notify', name] as const

/** Seeds the form from the stored view; an unconfigured site starts on with both events. */
export function draftFromNotify(n: PagesNotify | undefined): NotifyDraft {
  const events: NotifyEvent[] = n?.events ?? ['success', 'failure']
  return {
    enabled: n?.enabled ?? true,
    success: events.includes('success'),
    failure: events.includes('failure'),
    channelId: '',
  }
}

/** The server rejects an empty event list, so the form blocks saving it. */
export function draftIsValid(d: NotifyDraft): boolean {
  return d.success || d.failure
}

export function draftToUpdate(d: NotifyDraft): PagesNotifyUpdate {
  const events: NotifyEvent[] = []
  if (d.success) events.push('success')
  if (d.failure) events.push('failure')
  return {
    enabled: d.enabled,
    events,
    ...(d.channelId ? { channel_id: d.channelId } : {}),
  }
}

export function pagesNotifyQueryOptions(name: string) {
  return queryOptions({
    queryKey: notifyKey(name),
    queryFn: async ({ signal }): Promise<PagesNotify> => {
      return apiRequest<PagesNotify>(root(name), {
        fallbackMessage: 'notify failed',
        signal,
      })
    },
    staleTime: 30_000,
    retry: false,
  })
}

export function usePagesNotify(name: string) {
  return useQuery(pagesNotifyQueryOptions(name))
}

export function useSavePagesNotify(name: string) {
  return useApiMutation<PagesNotify, PagesNotifyUpdate>({
    fn: async (body) => {
      return apiRequest<PagesNotify>(root(name), {
        method: 'PUT',
        body,
        fallbackMessage: 'notify failed',
      })
    },
    invalidate: [notifyKey(name)],
  })
}
