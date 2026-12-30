import type { ExternalEngine, ExternalTlsMode } from '../types/externalDatabase'
import { DEFAULT_PORT, defaultTls, slug } from './connectDatabaseForm'

export interface ConnectionUrl {
  engine: ExternalEngine
  name: string
  host: string
  port: string
  username: string
  password: string
  database: string
  tls: ExternalTlsMode
  /** A mongodb seed list was cut to its first host. */
  extraHosts: boolean
}

export type ConnectionUrlProblem = 'scheme' | 'host' | 'malformed'

export const ENGINE_NAME: Record<ExternalEngine, string> = {
  postgres: 'PostgreSQL',
  mysql: 'MySQL',
  mariadb: 'MariaDB',
  mongodb: 'MongoDB',
  redis: 'Redis',
}

const SCHEMES: Record<string, ExternalEngine> = {
  postgres: 'postgres',
  postgresql: 'postgres',
  mysql: 'mysql',
  mariadb: 'mariadb',
  mongodb: 'mongodb',
  'mongodb+srv': 'mongodb',
  redis: 'redis',
  rediss: 'redis',
}

const MAX_LENGTH = 2048
const OFF = ['false', '0', 'no', 'disable', 'disabled']
const ON = ['true', '1', 'yes', 'require', 'required']

// Mirrors urlTLSMode in internal/extdb/hosted.go, except that a URL with no TLS setting keeps the form default.
function tlsMode(
  engine: ExternalEngine,
  scheme: string,
  query: URLSearchParams,
): ExternalTlsMode {
  const get = (...keys: string[]) =>
    keys
      .map((k) => query.get(k))
      .find((v) => v)
      ?.toLowerCase() ?? ''
  const mode = get('sslmode', 'ssl-mode')
  if (mode === 'disable' || mode === 'disabled') return 'disable'
  if (mode === 'allow' || mode === 'prefer' || mode === 'preferred')
    return 'prefer'
  if (mode === 'require' || mode === 'required') return 'require'
  if (mode === 'verify-ca' || mode === 'verify_ca') return 'verify-ca'
  if (mode === 'verify-full' || mode === 'verify_identity') return 'verify-full'
  const flag = get('tls', 'ssl')
  if (OFF.includes(flag)) return 'disable'
  if (ON.includes(flag)) return 'require'
  if (scheme === 'rediss' || scheme === 'mongodb+srv') return 'require'
  return defaultTls(engine)
}

// Accepts a bare URL or one copied as an env line, quoted or not.
function unwrap(text: string): string {
  return text
    .trim()
    .replace(/^(?:export\s+)?[A-Za-z_][A-Za-z0-9_]*\s*=\s*/, '')
    .replace(/^(["'])(.*)\1$/, '$2')
}

function analyze(text: string): ConnectionUrl | ConnectionUrlProblem {
  let raw = unwrap(text)
  if (raw.length > MAX_LENGTH || /\s/.test(raw)) return 'malformed'
  const scheme = /^([a-z0-9+.-]+):\/\//i.exec(raw)?.[1]?.toLowerCase() ?? ''
  const engine = SCHEMES[scheme]
  if (!engine) return 'scheme'
  let extraHosts = false
  if (engine === 'mongodb') {
    const seeds = /^([^:]+:\/\/(?:[^/?#]*@)?)([^/?#@,]+),[^/?#@]+(.*)$/.exec(
      raw,
    )
    if (seeds) {
      raw = `${seeds[1] ?? ''}${seeds[2] ?? ''}${seeds[3] ?? ''}`
      extraHosts = true
    }
  }
  try {
    const url = new URL(raw)
    // An unescaped # ? or / in a password moves the rest of it out of the authority.
    if (url.hash !== '' || url.pathname.includes('@')) return 'malformed'
    if (url.username === '' && url.search.includes('@')) return 'malformed'
    const host = url.hostname.startsWith('[')
      ? url.hostname.slice(1, -1)
      : decodeURIComponent(url.hostname)
    if (!/^([\p{L}\p{N}._-]+|[0-9a-f:.]+)$/iu.test(host)) return 'host'
    if (url.port === '0') return 'malformed'
    const path = decodeURIComponent(url.pathname.slice(1))
    if (path.includes('/')) return 'malformed'
    // A redis path is a database index, not a name.
    const database = engine === 'redis' ? '' : path
    const label = /^[\d.]+$|:/.test(host) ? '' : (host.split('.')[0] ?? '')
    return {
      engine,
      name: slug(database) || slug(label),
      host,
      port: url.port || String(DEFAULT_PORT[engine]),
      username: decodeURIComponent(url.username),
      password: decodeURIComponent(url.password),
      database,
      tls: tlsMode(engine, scheme, url.searchParams),
      extraHosts,
    }
  } catch {
    return 'malformed'
  }
}

export function parseConnectionUrl(text: string): ConnectionUrl | null {
  const out = analyze(text)
  return typeof out === 'string' ? null : out
}

/** connectionUrlProblem says why a string was refused, without quoting any of it. */
export function connectionUrlProblem(
  text: string,
): ConnectionUrlProblem | null {
  const out = analyze(text)
  return typeof out === 'string' ? out : null
}

// ref: c688a81103d8
