import { ApiError, readErrorMessage } from '../lib/apiError'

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
  const url = URL.createObjectURL(await res.blob())
  const a = document.createElement('a')
  a.href = url
  a.download = named?.[1] ?? `app-${app}-compose.tar`
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

// ref: efd958f366c6
