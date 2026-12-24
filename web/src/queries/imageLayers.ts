import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface ImageLayer {
  id: string
  created_by: string
  size_bytes: number
  created_at: string
}

export interface ImageLayers {
  layers: ImageLayer[]
  size_bytes: number
}

export function useImageLayers(node: string, id: string) {
  return useQuery({
    queryKey: ['image-layers', node, id] as const,
    queryFn: async ({ signal }) => {
      const params = new URLSearchParams({ id, node })
      const res = await fetch(`/api/v1/images/layers?${params.toString()}`, {
        signal,
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch image layers: ${res.status}`),
        )
      }
      return (await res.json()) as ImageLayers
    },
  })
}

// ref: a7a000f1978e
