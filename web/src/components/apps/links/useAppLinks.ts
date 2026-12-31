import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../../../lib/apiError'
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

async function parse(res: Response, what: string): Promise<AppLinksResource> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as AppLinksResource
}

export function appLinksQueryOptions(name: string) {
  return queryOptions({
    queryKey: keyFor(name),
    retry: false,
    queryFn: async ({ signal }) =>
      parse(await fetch(linksUrl(name), { signal }), 'fetch links'),
  })
}

export function useAppLinks(name: string) {
  return useQuery(appLinksQueryOptions(name))
}

export function useAddAppLink(name: string) {
  return useApiMutation<AppLinksResource, { label: string; url: string }>({
    meta: { errorToast: false },
    fn: async (body) =>
      parse(
        await fetch(linksUrl(name), {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }),
        'add link',
      ),
    invalidate: [keyFor(name)],
  })
}

export function useRemoveAppLink(name: string) {
  return useApiMutation<AppLinksResource, number>({
    meta: { errorToast: false },
    fn: async (id) =>
      parse(
        await fetch(`${linksUrl(name)}/${String(id)}`, { method: 'DELETE' }),
        'remove link',
      ),
    invalidate: [keyFor(name)],
  })
}

// ref: 74116b10dc88
