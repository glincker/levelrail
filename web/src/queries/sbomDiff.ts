import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface SbomDiffResult {
  state: 'ok' | 'not_scanned' | 'unavailable'
  note?: string
  added: { name: string; version?: string; license?: string }[]
  removed: { name: string; version?: string }[]
  changed: { name: string; from: string; to: string; to_license?: string }[]
  new_licenses: string[]
  truncated: boolean
}

export function useSbomDiff(
  appName: string,
  against: string,
  image: string,
  enabled: boolean,
) {
  return useQuery<SbomDiffResult, Error>({
    queryKey: ['sbom-diff', appName, against, image] as const,
    queryFn: ({ signal }) => {
      const q = new URLSearchParams({ against })
      if (image) q.set('image', image)
      return apiRequest<SbomDiffResult>(
        `/api/v1/apps/${encodeURIComponent(appName)}/sbom-diff?${q.toString()}`,
        { signal, fallbackMessage: 'compare packages failed' },
      )
    },
    enabled,
    retry: false,
  })
}

// ref: 9ed9cf46926f
