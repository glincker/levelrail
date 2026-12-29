import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface TimelineEntry {
  at: string
  source: 'alert' | 'deploy' | 'event' | 'node'
  title: string
  detail?: string
}

export interface AppIncidentTimeline {
  app: string
  from: string
  to: string
  entries: TimelineEntry[]
  probable_cause?: TimelineEntry
}

export const incidentTimelineKeys = {
  app: (name: string, from: string) =>
    ['apps', name, 'incident-timeline', from] as const,
}

export function appIncidentTimelineQueryOptions(name: string, from: string) {
  return queryOptions({
    queryKey: incidentTimelineKeys.app(name, from),
    queryFn: async ({ signal }): Promise<AppIncidentTimeline> => {
      return apiRequest<AppIncidentTimeline>(
        `/api/v1/apps/${encodeURIComponent(name)}/incident-timeline?from=${encodeURIComponent(from)}`,
        { fallbackMessage: 'Incident timeline failed', signal },
      )
    },
  })
}

export function useAppIncidentTimeline(name: string, from: string) {
  return useQuery(appIncidentTimelineQueryOptions(name, from))
}
