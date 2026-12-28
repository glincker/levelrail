import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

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
    queryFn: async (): Promise<FunctionPreview[]> => {
      const res = await fetch(
        `/api/v1/functions/${encodeURIComponent(name)}/previews`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch function previews: ${res.status}`),
        )
      }
      return ((await res.json()) as FunctionPreview[] | null) ?? []
    },
  })
}

// ref: 5c1f6978b2f3
