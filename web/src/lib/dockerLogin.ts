import { normalizeRegistryHost } from './registryHost'
import { splitArgv } from './splitArgv'

export interface DockerLogin {
  host: string
  username: string
  password: string
}

export type DockerLoginProblem = 'several' | 'keychain' | 'unreadable'

const HUB = 'docker.io'
const MAX_LENGTH = 32_768
const SEPARATORS = new Set(['&&', '||', ';', '|'])

const unquote = (s: string) => s.replace(/^(["'])(.*)\1$/, '$2')
// A shell variable names a secret, it is not the secret.
const literal = (s: string) => (s.startsWith('$') ? '' : s)

function fromCommand(text: string): DockerLogin | null {
  const joined = text.replace(/\\\r?\n/g, ' ')
  const m = /(?:^|\|)\s*(?:\$\s+)?(?:sudo\s+)?docker\s+login\b([^\r\n]*)/m.exec(
    joined,
  )
  if (!m) return null
  const args = splitArgv(m[1] ?? '')
  let username = ''
  let password = ''
  let server = ''
  for (let i = 0; i < args.length; i++) {
    const arg = args[i] ?? ''
    if (SEPARATORS.has(arg)) break
    if (arg === '--password-stdin') continue
    const flag = /^(-u|--username|-p|--password)(?:=(.*))?$/.exec(arg)
    if (flag) {
      const value = flag[2] ?? args[++i]
      if (value === undefined) return null
      if (flag[1] === '-u' || flag[1] === '--username')
        username = literal(unquote(value))
      else password = literal(unquote(value))
      continue
    }
    if (arg.startsWith('-') || server) return null
    server = arg
  }
  if (!server && !username && !password) return null
  const host = server ? normalizeRegistryHost(server) : HUB
  return host ? { host, username, password } : null
}

const isRecord = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v)

function parseJsonObject(text: string): Record<string, unknown> | null {
  const body = text.trim().replace(/,$/, '')
  try {
    const parsed: unknown = JSON.parse(
      body.startsWith('"') ? `{${body}}` : body,
    )
    return isRecord(parsed) ? parsed : null
  } catch {
    return null
  }
}

function decodeAuth(auth: string): [string, string] | null {
  try {
    const bytes = Uint8Array.from(atob(auth), (c) => c.charCodeAt(0))
    const pair = new TextDecoder().decode(bytes)
    const colon = pair.indexOf(':')
    if (colon < 1) return null
    return [pair.slice(0, colon), pair.slice(colon + 1)]
  } catch {
    return null
  }
}

function fromConfig(text: string): DockerLogin | DockerLoginProblem | null {
  const config = parseJsonObject(text)
  if (!config) return null
  const helper = Boolean(config.credsStore ?? config.credHelpers)
  const bare = Object.values(config).every((v) => isRecord(v) && 'auth' in v)
  const auths = isRecord(config.auths) ? config.auths : bare ? config : {}
  const keys = Object.keys(auths)
  if (keys.length > 1) return 'several'
  const key = keys[0]
  if (key === undefined) return helper ? 'keychain' : null
  const host = normalizeRegistryHost(key)
  const entry = auths[key]
  if (!host || !isRecord(entry)) return 'unreadable'
  if (typeof entry.auth === 'string' && entry.auth !== '') {
    const pair = decodeAuth(entry.auth)
    return pair ? { host, username: pair[0], password: pair[1] } : 'unreadable'
  }
  if (typeof entry.username === 'string' && typeof entry.password === 'string')
    return { host, username: entry.username, password: entry.password }
  return helper ? 'keychain' : 'unreadable'
}

function analyze(text: string): DockerLogin | DockerLoginProblem | null {
  if (text.length > MAX_LENGTH) return null
  return /^\s*[{"]/.test(text) ? fromConfig(text) : fromCommand(text)
}

export function parseDockerLogin(text: string): DockerLogin | null {
  const out = analyze(text)
  return typeof out === 'string' ? null : out
}

/** dockerLoginProblem says why a snippet was refused, without quoting any of it. */
export function dockerLoginProblem(text: string): DockerLoginProblem | null {
  const out = analyze(text)
  return typeof out === 'string' ? out : null
}

// ref: 8a4f49c6ab1a
