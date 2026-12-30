import { parseEnvBlock } from '../../lib/envParse'

type Signal = 'logs' | 'traces' | 'metrics'

export type ExportPaste =
  | {
      type: 'otlp'
      /** Null when only the generic variables were given. */
      signal: Signal | null
      endpoint: string
      headers: string
    }
  | {
      type: 'remoteWrite'
      endpoint: string
      username: string
      password: string
      /** The password is in a file on the Prometheus host. */
      passwordFile: boolean
    }

const SIGNALS: Signal[] = ['logs', 'traces', 'metrics']
const HTTP = /^https?:\/\/[^\s/@]+(\/\S*)?$/i

// OTEL writes headers as k=v pairs joined by commas, values percent-encoded.
function otelHeaders(raw: string): string {
  const lines: string[] = []
  for (const pair of raw.split(',')) {
    const at = pair.indexOf('=')
    if (at < 1) continue
    let value = pair.slice(at + 1).trim()
    try {
      value = decodeURIComponent(value)
    } catch {
      // A stray percent sign is kept as typed.
    }
    if (value) lines.push(`${pair.slice(0, at).trim()}: ${value}`)
  }
  return lines.join('\n')
}

function otlp(text: string): ExportPaste | 'several' | null {
  const env = new Map<string, string>()
  for (const { key, value } of parseEnvBlock(text))
    env.set(key.toUpperCase(), value.trim())
  const name = (kind: string, signal?: Signal) =>
    `OTEL_EXPORTER_OTLP_${signal ? `${signal.toUpperCase()}_` : ''}${kind}`
  const named = SIGNALS.filter(
    (s) => env.has(name('ENDPOINT', s)) || env.has(name('HEADERS', s)),
  )
  if (named.length > 1) return 'several'
  const signal = named[0]
  const pick = (kind: string) =>
    (signal ? env.get(name(kind, signal)) : '') || env.get(name(kind)) || ''
  const endpoint = pick('ENDPOINT')
  const headers = otelHeaders(pick('HEADERS'))
  if (endpoint ? !HTTP.test(endpoint) : !headers) return null
  return { type: 'otlp', signal: signal ?? null, endpoint, headers }
}

function remoteWrite(text: string): ExportPaste | 'several' | null {
  if (!/^\s*(remote_write|basic_auth)\s*:/m.test(text)) return null
  const all = (key: string) =>
    [...text.matchAll(new RegExp(`^[\\s-]*${key}\\s*:[ \\t]*(.*)$`, 'gm'))].map(
      (m) =>
        (m[1] ?? '')
          .trim()
          .replace(/\s+#.*$/, '')
          .replace(/^(["'])(.*)\1$/, '$2'),
    )
  const urls = all('url')
  if (urls.length > 1) return 'several'
  const endpoint = urls[0] ?? ''
  if (!HTTP.test(endpoint)) return null
  return {
    type: 'remoteWrite',
    endpoint,
    username: all('username')[0] ?? '',
    password: all('password')[0] ?? '',
    passwordFile: all('password_file').length > 0,
  }
}

function analyze(text: string): ExportPaste | 'several' | null {
  if (text.length > 16_384) return null
  return remoteWrite(text) ?? otlp(text)
}

export function parseExportPaste(text: string): ExportPaste | null {
  const out = analyze(text)
  return out === 'several' ? null : out
}

export function exportPasteHasSeveral(text: string): boolean {
  return analyze(text) === 'several'
}

// ref: ee9c5219d277
