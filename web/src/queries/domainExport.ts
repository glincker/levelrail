import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface DomainExport {
  files: { name: string; content: string }[] | null
  warnings?: string[]
}

async function fetchDomainExport(
  app: string,
  domain: string,
  signal?: AbortSignal,
): Promise<DomainExport> {
  const params = new URLSearchParams({ app, domain })
  const res = await fetch(`/api/v1/export?${params.toString()}`, { signal })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `export failed: ${res.status}`),
    )
  }
  return (await res.json()) as DomainExport
}

// staleTime 0: the dialog must show the settings as they are when it opens.
export function domainExportQuery(app: string, domain: string) {
  return queryOptions({
    queryKey: ['domain-export', app, domain],
    queryFn: ({ signal }) => fetchDomainExport(app, domain, signal),
    staleTime: 0,
  })
}

// ref: 711c403e1135
