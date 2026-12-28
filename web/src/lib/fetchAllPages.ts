import { ApiError, readErrorMessage } from './apiError'
import { readSignal } from './apiRequest'

// Follows ?offset until X-Total-Count is reached, so a list past the server's
// page cap is never silently cut off. tolerate statuses return no pages.
export async function fetchAllPages<B>(
  url: string,
  count: (body: B) => number,
  what: string,
  tolerate: readonly number[] = [],
  signal?: AbortSignal,
): Promise<B[]> {
  const bodies: B[] = []
  let offset = 0
  for (;;) {
    const sep = url.includes('?') ? '&' : '?'
    const res = await fetch(offset > 0 ? `${url}${sep}offset=${offset}` : url, {
      signal: readSignal(signal),
    })
    if (tolerate.includes(res.status)) return bodies
    if (!res.ok) {
      throw new ApiError(
        res.status,
        await readErrorMessage(res, `${what} failed: ${res.status}`),
      )
    }
    const body = (await res.json()) as B
    bodies.push(body)
    const n = count(body)
    offset += n
    const total = Number(res.headers.get('X-Total-Count'))
    if (n === 0 || !Number.isFinite(total) || total <= 0 || offset >= total) {
      return bodies
    }
  }
}

// ref: dcca3b52af60
