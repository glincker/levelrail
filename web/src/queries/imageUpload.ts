// Loads a docker save archive (internal/api/images_upload.go).
import { ApiError } from '../lib/apiError'
import { isAbortError, uploadWithProgress } from '../lib/uploadWithProgress'
import { useApiMutation } from './useApiMutation'

export interface ImageUploadResult {
  refs: string[]
  node?: string
  replaced?: string[]
}

export async function uploadImageFile(
  file: File,
  overwrite: boolean,
  onProgress?: (fraction: number) => void,
  signal?: AbortSignal,
): Promise<ImageUploadResult> {
  const res = await uploadWithProgress(
    `/api/v1/images/upload${overwrite ? '?overwrite=true' : ''}`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-tar' },
      body: file,
      onProgress,
      signal,
    },
  )
  if (!res.ok) {
    const body = (await res.json().catch(() => null)) as {
      error?: string
    } | null
    throw new ApiError(res.status, body?.error ?? `image upload: ${res.status}`)
  }
  return (await res.json()) as ImageUploadResult
}

export function useImageUpload() {
  return useApiMutation({
    // A cancelled upload resolves to null: it is neither a result nor an error.
    fn: (v: {
      file: File
      overwrite: boolean
      onProgress?: (fraction: number) => void
      signal?: AbortSignal
    }) =>
      uploadImageFile(v.file, v.overwrite, v.onProgress, v.signal).catch(
        (error: unknown) => {
          if (isAbortError(error)) return null
          throw error
        },
      ),
    invalidate: [],
  })
}

// ref: 677da4c65c05
