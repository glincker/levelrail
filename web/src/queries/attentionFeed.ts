import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// Mirrors internal/attention's Item as GET /api/v1/attention/feed returns
// it: items from sources that need a store query, already limited to what
// this session may see.
export interface AttentionFeedItem {
  id: string
  severity: 'critical' | 'warning' | 'info'
  kind: string
  subject: string
  title: string
  detail: string
  action: string
  link: string
  params?: Record<string, string>
  class?: 'incident' | 'recommendation'
}

export const attentionFeedKeys = {
  all: ['attention-feed'] as const,
}

export interface AttentionFeed {
  items: AttentionFeedItem[]
  // The server could not read every source.
  incomplete: boolean
}

export async function fetchAttentionFeed(
  signal?: AbortSignal,
): Promise<AttentionFeed> {
  const body = await apiRequest<{
    items?: AttentionFeedItem[]
    incomplete?: boolean
  }>('/api/v1/attention/feed', {
    fallbackMessage: 'fetch attention feed failed',
    signal,
  })
  return {
    items: Array.isArray(body.items) ? body.items : [],
    incomplete: body.incomplete === true,
  }
}

export function attentionFeedQueryOptions() {
  return queryOptions({
    queryKey: attentionFeedKeys.all,
    queryFn: ({ signal }) => fetchAttentionFeed(signal),
    select: (feed) => feed.items,
  })
}
