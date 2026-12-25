import { ApiError } from './apiError'

export type ImageUploadErrorKey =
  | 'imageUpload.unsupportedType'
  | 'imageUpload.tooLarge'
  | 'imageUpload.dimensions'
  | 'imageUpload.invalid'
  | 'imageUpload.urlInvalid'
  | 'imageUpload.urlBlocked'
  | 'imageUpload.urlFetchFailed'
  | 'imageUpload.urlDisabled'
  | 'imageUpload.rateLimited'
  | 'imageUpload.generic'

const KEYS: Record<string, ImageUploadErrorKey> = {
  image_unsupported_type: 'imageUpload.unsupportedType',
  image_too_large: 'imageUpload.tooLarge',
  image_dimensions_too_large: 'imageUpload.dimensions',
  image_invalid: 'imageUpload.invalid',
  image_url_invalid: 'imageUpload.urlInvalid',
  image_url_blocked: 'imageUpload.urlBlocked',
  image_url_fetch_failed: 'imageUpload.urlFetchFailed',
  image_url_import_disabled: 'imageUpload.urlDisabled',
  image_import_busy: 'imageUpload.rateLimited',
}

// Maps the server's image error codes to a short i18n key in the settings namespace.
export function imageUploadErrorKey(err: unknown): ImageUploadErrorKey {
  if (err instanceof ApiError && err.code) {
    return KEYS[err.code] ?? 'imageUpload.generic'
  }
  if (err instanceof ApiError && err.status === 429) {
    return 'imageUpload.rateLimited'
  }
  return 'imageUpload.generic'
}
