import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface FunctionPreview {
  pr_number: number
  branch: string
  status: string
  url?: string
  own_kv: boolean
}

export function useFunctionPreviews(name: string) {
  return useQuery({
    queryKey: ['function-previews', name],
    queryFn: async ({ signal }): Promise<FunctionPreview[]> => {
      return (
        (await apiRequest<FunctionPreview[] | null>(
          `/api/v1/functions/${encodeURIComponent(name)}/previews`,
          { fallbackMessage: 'fetch function previews', signal },
        )) ?? []
      )
    },
  })
}

// ref: 5c1f6978b2f3
