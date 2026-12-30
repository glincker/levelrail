import { parseEnvBlock } from '../../lib/envParse'
import { hostProblem } from '../../lib/formChecks'

export interface SmtpPaste {
  host: string
  port: number | null
  username: string
  password: string
  from: string
  /** Null keeps the chosen mode. */
  tlsMode: 'auto' | 'starttls' | 'tls' | null
}

const KEYS = {
  host: ['smtp_host', 'mail_host', 'email_host', 'smtp_server'],
  port: ['smtp_port', 'mail_port', 'email_port'],
  username: [
    'smtp_user',
    'smtp_username',
    'mail_username',
    'email_host_user',
    'email_user',
  ],
  password: [
    'smtp_pass',
    'smtp_password',
    'mail_password',
    'email_host_password',
    'email_password',
  ],
  from: ['email_from', 'smtp_from', 'mail_from', 'mail_from_address'],
} as const

function modeFor(port: number | null, secure: boolean): SmtpPaste['tlsMode'] {
  if (secure || port === 465) return 'tls'
  if (port === 587) return 'starttls'
  return port === null ? null : 'auto'
}

function build(
  host: string,
  rawPort: string,
  rest: Pick<SmtpPaste, 'username' | 'password' | 'from'>,
  secure: boolean,
): SmtpPaste | null {
  if (!host || hostProblem(host) !== null) return null
  const port = rawPort ? Number(rawPort) : null
  if (port !== null && !(Number.isInteger(port) && port >= 1 && port <= 65535))
    return null
  return { host, port, ...rest, tlsMode: modeFor(port, secure) }
}

function fromUrl(text: string): SmtpPaste | null {
  try {
    const url = new URL(text)
    const secure = url.protocol === 'smtps:'
    return build(
      url.hostname.replace(/^\[(.*)\]$/, '$1'),
      url.port || (secure ? '465' : '587'),
      {
        username: decodeURIComponent(url.username),
        password: decodeURIComponent(url.password),
        from: '',
      },
      secure,
    )
  } catch {
    return null
  }
}

/** parseSmtpPaste reads SMTP env lines in any order or an smtp(s):// URL, or returns null. */
export function parseSmtpPaste(text: string): SmtpPaste | null {
  if (text.length > 8192) return null
  const url =
    /^\s*(?:[A-Z_]+\s*=\s*)?["']?(smtps?:\/\/[^\s"']+)["']?\s*$/i.exec(text)
  if (url) return fromUrl(url[1] ?? '')
  const env = new Map<string, string>()
  for (const { key, value } of parseEnvBlock(text))
    env.set(key.toLowerCase(), value.trim())
  const pick = (names: readonly string[]) =>
    names.map((n) => env.get(n)).find((v) => v) ?? ''
  const from = pick(KEYS.from)
  return build(
    pick(KEYS.host),
    pick(KEYS.port),
    {
      username: pick(KEYS.username),
      password: pick(KEYS.password),
      from: /<([^<>]+)>/.exec(from)?.[1] ?? from,
    },
    false,
  )
}

// ref: f53ce02c7159
