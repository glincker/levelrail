import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../../../lib/apiRequest'
import { useApiMutation } from '../../../queries/useApiMutation'

export interface AppLink {
  id: number
  app: string
  label: string
  url: string
}

export interface AppLinksResource {
  app: string
  links: AppLink[]
  max: number
}

const keyFor = (name: string) => ['app-links', name] as const

function linksUrl(name: string): string {
  return `/api/v1/apps/${encodeURIComponent(name)}/links`
}

const request = (
  url: string,
  what: string,
  options?: { method?: string; body?: unknown; signal?: AbortSignal },
) =>
  apiRequest<AppLinksResource>(url, {
    ...options,
    fallbackMessage: `${what} failed`,
  })

export function appLinksQueryOptions(name: string) {
  return queryOptions({
    queryKey: keyFor(name),
    retry: false,
    queryFn: ({ signal }) => request(linksUrl(name), 'fetch links', { signal }),
  })
}

export function useAppLinks(name: string) {
  return useQuery(appLinksQueryOptions(name))
}

export function useAddAppLink(name: string) {
  return useApiMutation<AppLinksResource, { label: string; url: string }>({
    meta: { errorToast: false },
    fn: async (body) =>
      request(linksUrl(name), 'add link', { method: 'POST', body }),
    invalidate: [keyFor(name)],
  })
}

export function useRemoveAppLink(name: string) {
  return useApiMutation<AppLinksResource, number>({
    meta: { errorToast: false },
    fn: async (id) =>
      request(`${linksUrl(name)}/${String(id)}`, 'remove link', {
        method: 'DELETE',
      }),
    invalidate: [keyFor(name)],
  })
}

// ref: 74116b10dc88
