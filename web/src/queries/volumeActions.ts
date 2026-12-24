// POST /api/v1/apps/{name}/volumes/{volume}/wipe (internal/api/volume_wipe.go).
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { StepUpScope } from './envProtection'

export const volumeWipeStepUp = (app: string): StepUpScope => ({
  action: 'manage',
  app: `volume-wipe:${app}`,
})

async function post(url: string, body: unknown): Promise<void> {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `volume request failed: ${res.status}`),
    )
  }
}

const volumePath = (app: string, volume: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/volumes/${encodeURIComponent(volume)}`

const usageKey = ['storage', 'volume-usage']

export function useWipeVolume(app: string, volume: string) {
  return useApiMutation<void, { confirm_name: string }>({
    fn: (input) => post(`${volumePath(app, volume)}/wipe`, input),
    invalidate: [usageKey],
  })
}

export const volumeExportURL = (app: string, volume: string) =>
  `${volumePath(app, volume)}/export`

export interface VolumeImportResult {
  entries: number
  bytes: number
  warning?: string
}

export interface VolumeImportInput {
  archive: Blob
  overwrite: boolean
  onProgress: (fraction: number) => void
}

function errorText(text: string, fallback: string): string {
  try {
    const body = JSON.parse(text) as { error?: string }
    return body.error ?? fallback
  } catch {
    return fallback
  }
}

// XHR rather than fetch because only XHR reports upload progress.
function importVolume(
  app: string,
  volume: string,
  { archive, overwrite, onProgress }: VolumeImportInput,
): Promise<VolumeImportResult> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    const query = overwrite ? '?force=true' : ''
    xhr.open('POST', `${volumePath(app, volume)}/import${query}`)
    xhr.setRequestHeader('Content-Type', 'application/gzip')
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress(e.loaded / e.total)
    }
    xhr.onerror = () => reject(new ApiError(0, 'network'))
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve(JSON.parse(xhr.responseText) as VolumeImportResult)
        return
      }
      reject(
        new ApiError(
          xhr.status,
          errorText(xhr.responseText, `import failed: ${xhr.status}`),
        ),
      )
    }
    xhr.send(archive)
  })
}

export function useImportVolume(app: string, volume: string) {
  return useApiMutation<VolumeImportResult, VolumeImportInput>({
    fn: (input) => importVolume(app, volume, input),
    invalidate: [usageKey],
  })
}

// ref: 626cbdafedea
