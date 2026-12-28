// Loads a docker save archive (internal/api/images_upload.go).
import { ApiError } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export interface ImageUploadResult {
  refs: string[]
  node?: string
  replaced?: string[]
}

export async function uploadImageFile(
  file: File,
  overwrite: boolean,
): Promise<ImageUploadResult> {
  const res = await fetch(
    `/api/v1/images/upload${overwrite ? '?overwrite=true' : ''}`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-tar' },
      body: file,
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
    fn: (v: { file: File; overwrite: boolean }) =>
      uploadImageFile(v.file, v.overwrite),
    invalidate: [],
  })
}

// ref: 677da4c65c05
