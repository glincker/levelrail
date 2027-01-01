// Pure checks and text shaping for the proxy setup flows. Error values are
// i18n ids under proxyPage.flow.errors.

export type FieldError = 'required' | 'absolute' | 'dir' | 'host' | 'address'

const HOST =
  /^(?:[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?|\[[0-9A-Fa-f:]+\]|[0-9A-Fa-f]*:[0-9A-Fa-f:]+)$/

export function hostError(value: string): FieldError | null {
  const v = value.trim()
  if (v === '') return 'required'
  const dotted = /^[0-9.]+$/.test(v)
  if (dotted) {
    const parts = v.split('.')
    return parts.length === 4 && parts.every((p) => p !== '' && Number(p) < 256)
      ? null
      : 'host'
  }
  return v.length <= 253 && HOST.test(v) ? null : 'host'
}

// A host with an optional port, as the proxy check accepts it.
export function proxyAddressError(value: string): FieldError | null {
  const v = value.trim()
  if (v === '') return 'required'
  const ported = /^(\[[^\]]+\]|[^:]+):([0-9]{1,5})$/.exec(v)
  const [, host = v, port] = ported ?? []
  if (port !== undefined && (Number(port) < 1 || Number(port) > 65535)) {
    return 'address'
  }
  return hostError(host) === null ? null : 'address'
}

export function dirError(value: string): FieldError | null {
  const v = value.trim()
  if (v === '') return 'required'
  if (!v.startsWith('/')) return 'absolute'
  return v.includes('..') || /\s/.test(v) ? 'dir' : null
}

export type Change =
  | { type: 'value'; field: string; from: string; to: string }
  | { type: 'file'; verb: string; path: string }
  | { type: 'text'; text: string }

// The server lists changes as "field: old -> new" or "write path".
export function parseChange(line: string): Change {
  const value = /^([^:]+): (.*?) -> (.*)$/.exec(line)
  if (value) {
    const [, field = '', from = '', to = ''] = value
    return { type: 'value', field, from, to }
  }
  const file = /^(write|rewrite|remove|delete) (.+)$/.exec(line)
  if (file) {
    const [, verb = '', path = ''] = file
    return { type: 'file', verb, path }
  }
  return { type: 'text', text: line }
}

// The server fills upstreams with the address containers on this host use.
// For a proxy on another machine, swap in the address that machine can reach.
export function withUpstream(
  snippet: string,
  from: string,
  to: string,
): string {
  const next = to.trim()
  if (!from || !next) return snippet
  const wrapped =
    next.includes(':') && !next.startsWith('[') ? `[${next}]` : next
  return snippet.split(`${from}:`).join(`${wrapped}:`)
}

// Usual default locations, shown as such: the server cannot see them.
export const MANUAL_FILES = {
  caddy: {
    path: '/etc/caddy/Caddyfile',
    reload: 'caddy reload --config /etc/caddy/Caddyfile',
  },
  haproxy: {
    path: '/etc/haproxy/haproxy.cfg',
    reload: 'systemctl reload haproxy',
  },
} as const

// ref: 0f0272721ee3
