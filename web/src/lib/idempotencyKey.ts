import { ApiError } from './apiError'
import { randomId } from './randomId'

export const IDEMPOTENCY_HEADER = 'Idempotency-Key'

// Keys of actions whose answer never arrived, so sending one again cannot run it twice.
const unanswered = new Map<string, string>()

// The same path and body is the same action, so a resend after no answer reuses the key.
export function withKeyedInit<T>(
  path: string,
  init: RequestInit,
  send: (init: RequestInit) => Promise<T>,
): Promise<T> {
  const body = typeof init.body === 'string' ? init.body : ''
  return withIdempotencyKey(`${path} ${body}`, (key) =>
    send({
      ...init,
      headers: {
        ...(init.headers as Record<string, string> | undefined),
        [IDEMPOTENCY_HEADER]: key,
      },
    }),
  )
}

export async function withIdempotencyKey<T>(
  action: string,
  send: (key: string) => Promise<T>,
): Promise<T> {
  // Taken, not read: a second click while the first is in flight needs its own key.
  const key = unanswered.get(action) ?? randomId()
  unanswered.delete(action)
  try {
    return await send(key)
  } catch (err) {
    if (!(err instanceof ApiError)) unanswered.set(action, key)
    throw err
  }
}
