import { ApiError, readErrorMessage } from './apiError'
import { envNumber } from './shellLive'

const DEFAULT_READ_TIMEOUT_MS = 60_000

// Reads end when the caller cancels or after the timeout. Never use it for
// writes: aborting one would not undo what the server already did.
export function readSignal(signal?: AbortSignal): AbortSignal | undefined {
  if (typeof AbortSignal.timeout !== 'function') return signal
  const timeout = AbortSignal.timeout(
    envNumber(
      import.meta.env.VITE_API_READ_TIMEOUT_MS,
      DEFAULT_READ_TIMEOUT_MS,
    ),
  )
  if (!signal) return timeout
  return typeof AbortSignal.any === 'function'
    ? AbortSignal.any([signal, timeout])
    : signal
}

export interface ApiRequestOptions {
  method?: string
  body?: unknown
  signal?: AbortSignal
  // 'low' for background refreshes so a user's click is not queued behind them.
  priority?: 'high' | 'low' | 'auto'
  headers?: Record<string, string>
  // Text before ": <status>" in the error shown when the server sends no message.
  fallbackMessage: string
}

// Shared JSON fetch for query modules: JSON headers only when a body is sent,
// ApiError on a non-2xx response, null on 204.
export async function apiRequest<T>(
  path: string,
  {
    method,
    body,
    signal,
    priority,
    headers,
    fallbackMessage,
  }: ApiRequestOptions,
): Promise<T> {
  const hasBody = body !== undefined
  const isRead = !method || method === 'GET'
  const res = await fetch(path, {
    method,
    headers: hasBody
      ? { 'Content-Type': 'application/json', ...headers }
      : headers,
    body: hasBody ? JSON.stringify(body) : undefined,
    signal: isRead ? readSignal(signal) : signal,
    // An explicit undefined would override the request gate's 'low' default.
    ...(priority ? { priority } : {}),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${fallbackMessage}: ${res.status}`),
    )
  }
  if (res.status === 204) return null as T
  return (await res.json()) as T
}

// For helpers shared by reads and writes: only a GET may be cancelled.
export function methodSignal(
  method: string | undefined,
  signal?: AbortSignal,
): AbortSignal | undefined {
  return !method || method === 'GET' ? readSignal(signal) : undefined
}

// apiRequest for modules whose error text is just the method and path.
export function methodRequest<T>(
  method: string,
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(path, {
    method,
    body,
    signal,
    fallbackMessage: `${method} ${path} failed`,
  })
}
