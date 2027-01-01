import { ApiError } from './apiError'

// A refused or absent source: not part of this viewer's picture.
export function isHiddenError(e: unknown): boolean {
  return e instanceof ApiError && [401, 403, 404].includes(e.status)
}

// A refused or absent source is not part of this viewer's picture; any other failure hides problems.
export function sourcesIncomplete(errors: Array<Error | null>): boolean {
  return errors.some((e) => e !== null && !isHiddenError(e))
}

// ref: 33f1178dc951
