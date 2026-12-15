// GET/PUT /api/v1/projects/{id}/image-signing and POST .../verify (internal/api/project_image_signing.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// "" follows the instance default.
export type ImageSigningMode = '' | 'off' | 'warn' | 'enforce'

export interface ImageSigningKey {
  fingerprint: string
  pem: string
}

export interface ImageSigning {
  project_id: string
  mode: ImageSigningMode
  effective_mode: Exclude<ImageSigningMode, ''>
  keys: ImageSigningKey[]
}

export interface ImageSigningInput {
  mode: ImageSigningMode
  keys: string[]
}

export interface ImageSigningVerify {
  image: string
  digest: string
  verified: boolean
  key_fingerprint?: string
  reason?: string
  detail?: string
}

export const imageSigningKeys = {
  detail: (projectId: string) =>
    ['projects', projectId, 'image-signing'] as const,
}

function base(projectId: string): string {
  return `/api/v1/projects/${encodeURIComponent(projectId)}/image-signing`
}

export function useImageSigning(projectId: string) {
  return useQuery({
    queryKey: imageSigningKeys.detail(projectId),
    queryFn: ({ signal }) =>
      apiRequest<ImageSigning>(base(projectId), {
        signal,
        fallbackMessage: 'load image signing failed',
      }),
  })
}

export function useSaveImageSigning(projectId: string) {
  return useApiMutation<ImageSigning, ImageSigningInput>({
    meta: { errorToast: false },
    invalidate: [imageSigningKeys.detail(projectId)],
    fn: (input) =>
      apiRequest<ImageSigning>(base(projectId), {
        method: 'PUT',
        body: input,
        fallbackMessage: 'save image signing failed',
      }),
  })
}

export function useVerifyImageSigning(projectId: string) {
  return useApiMutation<ImageSigningVerify, string>({
    meta: { errorToast: false },
    invalidate: [],
    fn: (image) =>
      apiRequest<ImageSigningVerify>(`${base(projectId)}/verify`, {
        method: 'POST',
        body: { image },
        fallbackMessage: 'verify image failed',
      }),
  })
}

// ref: 25b5ce1d0559
