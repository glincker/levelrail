import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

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
      return apiRequest<ImageLayers>(
        `/api/v1/images/layers?${params.toString()}`,
        { signal, fallbackMessage: 'fetch image layers' },
      )
    },
  })
}

// ref: a7a000f1978e
