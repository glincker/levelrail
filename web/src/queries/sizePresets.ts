// GET /api/v1/size-presets: the app sizes the CLI and API use.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { APP_SIZES, sizesFromPresets, type AppSize } from '../lib/appSizes'
import { readSignal } from '../lib/apiRequest'

async function fetchAppSizes(signal?: AbortSignal): Promise<AppSize[]> {
  const res = await fetch('/api/v1/size-presets', {
    signal: readSignal(signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch size presets failed: ${res.status}`),
    )
  }
  const sizes = sizesFromPresets(await res.json())
  if (sizes.length === 0) throw new Error('no size presets')
  return sizes
}

/** The built-in three stand in while loading, and after a failure with `failed` set. */
export function useAppSizes(): { sizes: readonly AppSize[]; failed: boolean } {
  const { data, isError } = useQuery({
    queryKey: ['size-presets'],
    queryFn: ({ signal }) => fetchAppSizes(signal),
    staleTime: 60_000,
    retry: false,
  })
  return { sizes: data ?? APP_SIZES, failed: isError && !data }
}

// ref: 00451eba9c0f
