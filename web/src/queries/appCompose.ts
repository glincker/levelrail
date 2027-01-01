import { ApiError, readErrorMessage } from '../lib/apiError'
import { downloadBlob } from '../lib/download'

// Downloads GET /api/v1/apps/{name}/export: plain Compose files in a tar, no secret values.
export async function downloadAppCompose(app: string): Promise<void> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(app)}/export?format=compose`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `export failed: ${String(res.status)}`),
    )
  }
  const named = /filename="([^"]+)"/.exec(
    res.headers.get('Content-Disposition') ?? '',
  )
  downloadBlob(named?.[1] ?? `app-${app}-compose.tar`, await res.blob())
}

// ref: efd958f366c6
