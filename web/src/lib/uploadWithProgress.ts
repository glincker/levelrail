// XHR because fetch cannot report upload progress. Settles with a Response, so
// callers read server errors the same way they read them after fetch.
import { ApiError } from './apiError'

export interface UploadOptions {
  method: 'POST' | 'PUT'
  headers?: Record<string, string>
  body: Blob
  onProgress?: (fraction: number) => void
  signal?: AbortSignal
}

const BODYLESS_STATUSES = [204, 205, 304]
const KEPT_HEADERS = ['Content-Type', 'Retry-After']

const aborted = () => new DOMException('upload cancelled', 'AbortError')

export function uploadWithProgress(
  url: string,
  { method, headers, body, onProgress, signal }: UploadOptions,
): Promise<Response> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(aborted())
      return
    }
    const xhr = new XMLHttpRequest()
    xhr.open(method, url)
    for (const [name, value] of Object.entries(headers ?? {})) {
      xhr.setRequestHeader(name, value)
    }
    const cancel = () => xhr.abort()
    const done = () => signal?.removeEventListener('abort', cancel)
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress?.(e.loaded / e.total)
    }
    xhr.upload.onload = () => onProgress?.(1)
    xhr.onload = () => {
      done()
      const kept = new Headers()
      for (const name of KEPT_HEADERS) {
        const value = xhr.getResponseHeader(name)
        if (value) kept.set(name, value)
      }
      resolve(
        new Response(
          BODYLESS_STATUSES.includes(xhr.status) ? null : xhr.responseText,
          { status: xhr.status, headers: kept },
        ),
      )
    }
    xhr.onerror = () => {
      done()
      reject(new ApiError(0, 'upload failed: network error'))
    }
    xhr.onabort = () => {
      done()
      reject(aborted())
    }
    signal?.addEventListener('abort', cancel)
    xhr.send(body)
  })
}

export function isAbortError(error: unknown): boolean {
  return error instanceof DOMException && error.name === 'AbortError'
}
