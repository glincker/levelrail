export interface HeartbeatValues {
  url: string
  failUrl: string
  clear: boolean
}

export const EMPTY_HEARTBEAT: HeartbeatValues = {
  url: '',
  failUrl: '',
  clear: false,
}

// The server rejects a failure URL without a ping URL.
export function heartbeatIncomplete(v: HeartbeatValues): boolean {
  return !v.clear && v.url.trim() === '' && v.failUrl.trim() !== ''
}

// Blank means keep: the stored URLs never reach the browser.
export function heartbeatRequest(v: HeartbeatValues) {
  if (v.clear) return { heartbeat_clear: true }
  const url = v.url.trim()
  if (url === '') return {}
  const failUrl = v.failUrl.trim()
  return {
    heartbeat_url: url,
    ...(failUrl ? { heartbeat_fail_url: failUrl } : {}),
  }
}

// ref: 3656a934d09d
