import { ApiError } from './apiError'

export type ImageUploadErrorKey =
  | 'imageUpload.unsupportedType'
  | 'imageUpload.tooLarge'
  | 'imageUpload.dimensions'
  | 'imageUpload.invalid'
  | 'imageUpload.generic'

const KEYS: Record<string, ImageUploadErrorKey> = {
  image_unsupported_type: 'imageUpload.unsupportedType',
  image_too_large: 'imageUpload.tooLarge',
  image_dimensions_too_large: 'imageUpload.dimensions',
  image_invalid: 'imageUpload.invalid',
}

// Maps the server's image error codes to a short i18n key in the settings namespace.
export function imageUploadErrorKey(err: unknown): ImageUploadErrorKey {
  if (err instanceof ApiError && err.code) {
    return KEYS[err.code] ?? 'imageUpload.generic'
  }
  return 'imageUpload.generic'
}
