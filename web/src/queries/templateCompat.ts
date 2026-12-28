// GET /api/v1/templates/compat: templates that failed to install on this host, with fix text.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface TemplateCompatRow {
  template_id: string
  node_arch: string
  class: string
  detail?: string
  failures: number
  first_seen: string
  last_seen: string
  cause: string
  fix: string
}

export const templateCompatKeys = {
  all: ['template-compat'] as const,
}

export function templateCompatQueryOptions() {
  return queryOptions({
    queryKey: templateCompatKeys.all,
    queryFn: async ({ signal }): Promise<TemplateCompatRow[]> => {
      return (
        (await apiRequest<TemplateCompatRow[] | null>(
          '/api/v1/templates/compat',
          { fallbackMessage: 'fetch template compat failed', signal },
        )) ?? []
      )
    },
    staleTime: 60_000,
  })
}

export function useTemplateCompat() {
  return useQuery(templateCompatQueryOptions())
}
