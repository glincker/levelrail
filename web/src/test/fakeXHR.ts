import { vi } from 'vitest'

/** XMLHttpRequest stand-in: a test drives progress and the answer by hand. */
export class FakeXHR {
  static sent: FakeXHR[] = []
  method = ''
  url = ''
  headers: Record<string, string> = {}
  body: Blob | null = null
  status = 0
  responseText = ''
  aborted = false
  upload: {
    onprogress:
      | ((e: {
          lengthComputable: boolean
          loaded: number
          total: number
        }) => void)
      | null
    onload: (() => void) | null
  } = { onprogress: null, onload: null }
  onload: (() => void) | null = null
  onerror: (() => void) | null = null
  onabort: (() => void) | null = null

  open(method: string, url: string) {
    this.method = method
    this.url = url
  }
  setRequestHeader(name: string, value: string) {
    this.headers[name] = value
  }
  getResponseHeader() {
    return null
  }
  send(body: Blob) {
    this.body = body
    FakeXHR.sent.push(this)
  }
  abort() {
    this.aborted = true
    this.onabort?.()
  }
  progress(loaded: number, total: number) {
    this.upload.onprogress?.({ lengthComputable: true, loaded, total })
  }
  respond(status: number, body: unknown) {
    this.status = status
    this.responseText = JSON.stringify(body)
    this.onload?.()
  }
}

export function stubXHR() {
  FakeXHR.sent = []
  vi.stubGlobal('XMLHttpRequest', FakeXHR)
}

export function lastXHR(): FakeXHR {
  const xhr = FakeXHR.sent.at(-1)
  if (!xhr) throw new Error('nothing was uploaded')
  return xhr
}
