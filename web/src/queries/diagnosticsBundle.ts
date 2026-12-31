import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export interface DiagnosticsBundle {
  blob: Blob
  filename: string
}

// The filename comes from Content-Disposition so it matches the CLI's.
export async function fetchDiagnosticsBundle(): Promise<DiagnosticsBundle> {
  const res = await fetch('/api/v1/system/diagnostics-bundle', {
    cache: 'no-store',
  })
  if (!res.ok)
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `diagnostics bundle failed: ${String(res.status)}`,
      ),
    )
  const match = /filename="?([^";]+)"?/.exec(
    res.headers.get('Content-Disposition') ?? '',
  )
  return {
    blob: await res.blob(),
    filename: match?.[1] ?? 'levelrail-diagnostics.zip',
  }
}

export function useDiagnosticsBundle() {
  return useApiMutation<DiagnosticsBundle>({
    fn: fetchDiagnosticsBundle,
    invalidate: [],
  })
}

// ref: 510f41a5c83a
