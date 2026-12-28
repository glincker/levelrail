import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { readSignal } from '../lib/apiRequest'

// Mirrors internal/telemetry's SourceMap wire shape.
export interface SourceMapFile {
  release: string
  file: string
  size_bytes: number
  uploaded_ns: number
}

export function useSourceMaps(app: string) {
  return useQuery({
    queryKey: [...appKeys.detail(app), 'sourcemaps'] as const,
    queryFn: async ({ signal }): Promise<SourceMapFile[]> => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(app)}/sourcemaps`,
        { signal: readSignal(signal) },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `fetch source maps failed: ${String(res.status)}`,
          ),
        )
      }
      const body = (await res.json()) as { sourcemaps?: SourceMapFile[] | null }
      return body.sourcemaps ?? []
    },
  })
}

// ref: ddf7825f4488
