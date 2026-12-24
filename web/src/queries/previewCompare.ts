import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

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
    queryFn: async () => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/${prNumber}/compare`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `compare preview failed: ${res.status}`),
        )
      }
      return (await res.json()) as PreviewCompare
    },
  })
}
