import { ApiError } from './apiError'
import { liveMs } from './pollTier'

const MISSING_STATUSES = [404, 501]

export function pollUnlessMissing(intervalMs: number, topic?: string) {
  return (query: { state: { error: Error | null } }): number | false => {
    const err = query.state.error
    if (err instanceof ApiError && MISSING_STATUSES.includes(err.status)) {
      return false
    }
    return topic === undefined ? intervalMs : liveMs(intervalMs, topic)
  }
}
