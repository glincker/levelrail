import { ApiError } from './apiError'

type DropErrorKey =
  | 'drop.errors.tooLarge'
  | 'drop.errors.nameTaken'
  | 'drop.errors.rejected'
  | 'drop.errors.nameHeld'
  | 'drop.errors.network'
  | 'drop.errors.tooManyFiles'
  | 'drop.errors.generic'

/** The publish failed and removing the app it created waits for approval, so the app is still there. */
export class HeldCleanupError extends ApiError {
  constructor(cause: unknown, held: string) {
    const reason = cause instanceof Error ? cause.message : String(cause)
    super(cause instanceof ApiError ? cause.status : 0, `${reason} ${held}`)
    this.name = 'HeldCleanupError'
  }
}

export function dropErrorKey(err: unknown): {
  key: DropErrorKey
  detail?: string
} {
  // Before the status keys, which would drop the part about the app that stays.
  if (err instanceof HeldCleanupError)
    return { key: 'drop.errors.generic', detail: err.message }
  if (err instanceof ApiError) {
    if (err.status === 413)
      return { key: 'drop.errors.tooLarge', detail: err.message }
    if (err.code === 'app_name_held') return { key: 'drop.errors.nameHeld' }
    if (err.status === 409) return { key: 'drop.errors.nameTaken' }
    if (err.status === 400)
      return { key: 'drop.errors.rejected', detail: err.message }
    if (err.status === 0) return { key: 'drop.errors.network' }
    return { key: 'drop.errors.generic', detail: err.message }
  }
  if (err instanceof Error && err.message === 'too-many-files') {
    return { key: 'drop.errors.tooManyFiles' }
  }
  return { key: 'drop.errors.generic' }
}

// ref: 6b165fe12745
