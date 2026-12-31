import { ApiError, readErrorMessage } from '../lib/apiError'
import { containerFileDownloadUrl } from './containerFiles'
import { useApiMutation } from './useApiMutation'

async function send(url: string, init: RequestInit): Promise<void> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
}

function filesUrl(app: string, path: string, suffix = ''): string {
  return `/api/v1/apps/${encodeURIComponent(app)}/container-files${suffix}?path=${encodeURIComponent(path)}`
}

// Every change can affect any open folder of the app, so all listings are refetched.
function useFilesMutation<T>(app: string, fn: (vars: T) => Promise<void>) {
  return useApiMutation<void, T>({
    fn,
    invalidate: [['container-files', app]],
  })
}

export function useWriteContainerFile(app: string) {
  return useFilesMutation(app, (vars: { path: string; body: Blob | string }) =>
    send(filesUrl(app, vars.path), { method: 'PUT', body: vars.body }),
  )
}

export function useMakeContainerFolder(app: string) {
  return useFilesMutation(app, (vars: { path: string }) =>
    send(filesUrl(app, vars.path, '/mkdir'), { method: 'POST' }),
  )
}

export function useDeleteContainerPath(app: string) {
  return useFilesMutation(app, (vars: { path: string; recursive: boolean }) =>
    send(
      `${filesUrl(app, vars.path)}${vars.recursive ? '&recursive=true' : ''}`,
      { method: 'DELETE' },
    ),
  )
}

/** Returns the file as text, or null when it is not valid UTF-8 text. */
export async function fetchContainerFileText(
  app: string,
  path: string,
  signal?: AbortSignal,
): Promise<string | null> {
  const res = await fetch(containerFileDownloadUrl(app, path), { signal })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `open file failed: ${res.status}`),
    )
  }
  const bytes = await res.arrayBuffer()
  try {
    // ignoreBOM keeps a byte order mark in the text so saving does not drop it.
    const text = new TextDecoder('utf-8', {
      fatal: true,
      ignoreBOM: true,
    }).decode(bytes)
    return text.includes('\u0000') ? null : text
  } catch {
    return null
  }
}

// ref: 9d5a39919544
