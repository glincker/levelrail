// Fetchers for the app volume file endpoints (internal/api/app_volume_files.go).
import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'

export type VolumeFileEntry = {
  name: string
  path: string
  type: 'file' | 'dir' | 'symlink' | 'other'
  size: number
  mode: string
  mod_time: string
}

export type VolumeFileListing = {
  path: string
  entries: VolumeFileEntry[]
  truncated: boolean
}

const base = (app: string, volume: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/volumes/${encodeURIComponent(volume)}/files`

export const volumeFileKeys = {
  all: (app: string, volume: string) => ['volume-files', app, volume] as const,
  dir: (app: string, volume: string, dir: string) =>
    ['volume-files', app, volume, dir] as const,
}

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function volumeFilesQueryOptions(
  app: string,
  volume: string,
  dir: string,
) {
  return queryOptions({
    queryKey: volumeFileKeys.dir(app, volume, dir),
    queryFn: async ({ signal }) => {
      return apiRequest<VolumeFileListing>(
        `${base(app, volume)}?path=${encodeURIComponent(dir)}`,
        { fallbackMessage: 'list volume files failed', signal },
      )
    },
  })
}

export function useVolumeFiles(app: string, volume: string, dir: string) {
  return useQuery({
    ...volumeFilesQueryOptions(app, volume, dir),
    retry: false,
  })
}

export function volumeFileDownloadURL(
  app: string,
  volume: string,
  path: string,
) {
  return `${base(app, volume)}/content?path=${encodeURIComponent(path)}`
}

// Probed first so a refusal (the size caps) can be shown, then the browser streams it to disk.
export function useDownloadVolumeFolder(app: string, volume: string) {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async (path: string) => {
      const url = `${volumeFileDownloadURL(app, volume, path)}&archive=tar.gz`
      const probe = new AbortController()
      const res = await fetch(url, { signal: probe.signal })
      if (!res.ok) return fail(res, 'download folder')
      probe.abort()
      const name = path.split('/').filter(Boolean).at(-1) ?? volume
      const a = document.createElement('a')
      a.href = url
      a.download = `${name}.tar.gz`
      document.body.appendChild(a)
      a.click()
      a.remove()
    },
  })
}

// XHR because fetch cannot report upload progress.
function putWithProgress(
  url: string,
  file: File,
  onProgress: (fraction: number) => void,
): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('PUT', url)
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress(e.loaded / e.total)
    }
    xhr.onerror = () =>
      reject(new ApiError(0, 'upload volume file failed: network'))
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) return resolve()
      let message = `upload volume file failed: ${xhr.status}`
      try {
        const body = JSON.parse(xhr.responseText) as { error?: string }
        message = body.error ?? message
      } catch {
        // A proxy error page is not JSON, the status message stands.
      }
      reject(new ApiError(xhr.status, message))
    }
    xhr.send(file)
  })
}

export function useUploadVolumeFile(app: string, volume: string) {
  const qc = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async (vars: {
      path: string
      file: File
      onProgress?: (fraction: number) => void
    }) => {
      const url = `${base(app, volume)}/content?path=${encodeURIComponent(vars.path)}`
      if (vars.onProgress) {
        return putWithProgress(url, vars.file, vars.onProgress)
      }
      const res = await fetch(url, { method: 'PUT', body: vars.file })
      if (!res.ok) return fail(res, 'upload volume file')
    },
    onSuccess: () =>
      qc.invalidateQueries({ queryKey: volumeFileKeys.all(app, volume) }),
  })
}

export function useDeleteVolumeFile(app: string, volume: string) {
  const qc = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async (path: string) => {
      const res = await fetch(volumeFileDownloadURL(app, volume, path), {
        method: 'DELETE',
      })
      if (!res.ok) return fail(res, 'delete volume file')
    },
    onSuccess: () =>
      qc.invalidateQueries({ queryKey: volumeFileKeys.all(app, volume) }),
  })
}

export function useVolumeFileText(
  app: string,
  volume: string,
  path: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: [...volumeFileKeys.all(app, volume), 'text', path],
    enabled,
    retry: false,
    gcTime: 0,
    queryFn: async ({ signal }) => {
      const res = await fetch(volumeFileDownloadURL(app, volume, path), {
        signal: readSignal(signal),
      })
      if (!res.ok) return fail(res, 'read volume file')
      return res.text()
    },
  })
}
