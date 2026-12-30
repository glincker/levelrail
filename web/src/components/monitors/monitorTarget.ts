export interface MonitorTarget {
  kind: 'http' | 'tcp' | 'tls' | 'ping'
  url: string
  host: string
  port: string
}

const HOST = /^[\p{L}\p{N}_-]+(\.[\p{L}\p{N}_-]+)*\.?$/u
const IPV6 = /^(?=.*:.*:)[0-9a-f:.]+$/i

function validHost(host: string): boolean {
  return IPV6.test(host) || HOST.test(host)
}

// A single word is too likely to be a name or a typo to guess a ping from.
function looksLikeAddress(host: string): boolean {
  if (IPV6.test(host)) return true
  return HOST.test(host) && (host.includes('.') || host === 'localhost')
}

/** parseMonitorTarget guesses the check a pasted address is for, or returns null. */
export function parseMonitorTarget(text: string): MonitorTarget | null {
  const raw = text.trim()
  if (raw === '' || raw.length > 2048 || /\s/.test(raw)) return null
  const scheme = /^([a-z][a-z0-9+.-]*):\/\//i.exec(raw)?.[1]?.toLowerCase()
  if (scheme === 'http' || scheme === 'https') {
    try {
      const url = new URL(raw)
      if (!url.hostname || url.username || url.password) return null
      return { kind: 'http', url: raw, host: '', port: '' }
    } catch {
      return null
    }
  }
  if (scheme && !['tcp', 'tls', 'ssl'].includes(scheme)) return null
  const rest = scheme ? raw.slice(scheme.length + 3).replace(/\/$/, '') : raw
  if (IPV6.test(rest)) {
    return scheme ? null : { kind: 'ping', url: '', host: rest, port: '' }
  }
  const m = /^(?:\[([^\]]+)\]|([^:/@?#[\]]+))(?::(\d{1,5}))?$/.exec(rest)
  if (!m) return null
  const host = m[1] ?? m[2] ?? ''
  const port = m[3] ?? ''
  if (!validHost(host)) return null
  if (port && (Number(port) < 1 || Number(port) > 65535)) return null
  if (scheme === 'tls' || scheme === 'ssl') {
    return { kind: 'tls', url: '', host, port: port || '443' }
  }
  if (port) {
    const kind = !scheme && port === '443' ? 'tls' : 'tcp'
    return { kind, url: '', host, port }
  }
  if (scheme || !looksLikeAddress(host)) return null
  return { kind: 'ping', url: '', host, port: '' }
}

// ref: 973c9ada67a2
