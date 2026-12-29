import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// Mirrors internal/api's previewCompareResource. Variables carry names and kinds only.
export interface PreviewCompareSide {
  app: string
  commit_sha?: string
  image: string
  image_bytes: number
  memory_bytes: number
  nano_cpus: number
  replicas: number
}

export type PreviewVariableKind = 'literal' | 'secret' | 'database' | 'vault'

export interface PreviewCompareVariable {
  name: string
  production?: PreviewVariableKind
  preview?: PreviewVariableKind
}

export interface PreviewCompare {
  production: PreviewCompareSide
  preview: PreviewCompareSide
  variables: PreviewCompareVariable[]
}

export function usePreviewCompare(appName: string, prNumber: number) {
  return useQuery({
    queryKey: ['apps', appName, 'previews', prNumber, 'compare'],
    queryFn: async ({ signal }) => {
      return apiRequest<PreviewCompare>(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/${prNumber}/compare`,
        { fallbackMessage: 'compare preview failed', signal },
      )
    },
  })
}
