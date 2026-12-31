import { hostProblem, sshUserProblem } from './formChecks'
import { splitArgv } from './splitArgv'

export interface SshTarget {
  host: string
  port: string
  username: string
  /** The text named a key file, which a browser cannot read from a path. */
  keyIgnored: boolean
}

export type SshProblem = 'route' | 'several'

const ROUTE_KEYS = ['proxyjump', 'proxycommand']
// ssh options that take a value and do not change which server is reached.
const VALUE_FLAGS = 'bcDeEmLOQRSw'

function build(
  host: string,
  port: string,
  username: string,
  keyIgnored: boolean,
): SshTarget | null {
  if (!host || hostProblem(host) !== null) return null
  if (username && sshUserProblem(username) !== null) return null
  if (port && !(/^\d{1,5}$/.test(port) && +port >= 1 && +port <= 65535))
    return null
  return { host, port: port || '22', username, keyIgnored }
}

function fromUrl(text: string): SshTarget | null {
  try {
    const url = new URL(text)
    return build(
      url.hostname.replace(/^\[(.*)\]$/, '$1'),
      url.port,
      decodeURIComponent(url.username),
      false,
    )
  } catch {
    return null
  }
}

function fromCommand(args: string[]): SshTarget | SshProblem | null {
  let port = ''
  let username = ''
  let keyIgnored = false
  let destination = ''
  for (let i = 0; i < args.length; i++) {
    const arg = args[i] ?? ''
    if (!arg.startsWith('-')) {
      // Anything after the destination is a remote command.
      if (destination) break
      destination = arg
      continue
    }
    const flag = arg.charAt(1)
    if (flag === 'J' || flag === 'W' || flag === 'F') return 'route'
    if (!'piol'.includes(flag)) {
      if (VALUE_FLAGS.includes(flag) && arg.length === 2) i++
      continue
    }
    const value = arg.slice(2) || args[++i] || ''
    if (flag === 'p') port = value
    else if (flag === 'l') username = value
    else if (flag === 'i') keyIgnored = true
    else {
      const [key = '', ...rest] = value.split(/[=\s]+/)
      const name = key.toLowerCase()
      if (ROUTE_KEYS.includes(name)) return 'route'
      if (name === 'port') port = rest.join('')
      if (name === 'user') username = rest.join('')
      if (name === 'identityfile') keyIgnored = true
    }
  }
  if (destination.startsWith('ssh://')) return fromUrl(destination)
  const at = destination.lastIndexOf('@')
  return build(
    destination.slice(at + 1),
    port,
    at < 0 ? username : destination.slice(0, at),
    keyIgnored,
  )
}

function fromConfigBlock(lines: string[]): SshTarget | SshProblem | null {
  const options = new Map<string, string>()
  let hosts = 0
  for (const line of lines) {
    const m = /^([A-Za-z]+)(?:\s*=\s*|\s+)(.+)$/.exec(line)
    if (!m) return null
    const key = (m[1] ?? '').toLowerCase()
    if (key === 'host') hosts++
    options.set(key, (m[2] ?? '').replace(/^"(.*)"$/, '$1'))
  }
  if (hosts > 1) return 'several'
  if (ROUTE_KEYS.some((k) => (options.get(k) ?? 'none') !== 'none'))
    return 'route'
  if (hosts === 0 && !options.has('hostname')) return null
  return build(
    options.get('hostname') ?? options.get('host') ?? '',
    options.get('port') ?? '',
    options.get('user') ?? '',
    options.has('identityfile'),
  )
}

function analyze(text: string): SshTarget | SshProblem | null {
  if (text.length > 4096) return null
  const lines = text
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter((l) => l !== '' && !l.startsWith('#'))
  const first = lines[0]
  if (first === undefined) return null
  const command = /^(?:\$\s+)?ssh\s+(.+)$/.exec(first)
  if (command)
    return lines.length === 1 ? fromCommand(splitArgv(command[1] ?? '')) : null
  if (lines.length === 1 && first.startsWith('ssh://')) return fromUrl(first)
  return fromConfigBlock(lines)
}

export function parseSshTarget(text: string): SshTarget | null {
  const out = analyze(text)
  return typeof out === 'string' ? null : out
}

export function sshTargetProblem(text: string): SshProblem | null {
  const out = analyze(text)
  return typeof out === 'string' ? out : null
}

// ref: 240d02eb1c73
