// Drafts live in plain localStorage, so secret-looking values are never written.

const SECRET_FIELD = /password|secret|token|key/i
const SECRET_ENV_KEY =
  /password|passwd|pwd|secret|token|key|credential|private|dsn|salt|conn(ection)?_?str|(database|db|redis|mongo(db)?|mysql|postgres(ql)?|amqp|rabbitmq|smtp|broker|cache|queue)_?(url|uri)/i
const ENV_CONTAINER = /^(env|envs|envVars|environment|secrets|variables|vars)$/i
const URL_CREDENTIALS = /\/\/[^/\s:@]*:[^/\s@$]+@/
// `KEY=value` or `KEY: value` inside pasted compose or env text.
const ASSIGNMENT = /^(\s*(?:-\s+)?["']?)([A-Za-z_][\w.-]*)(\s*[=:]\s*)(.+)$/

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

function redactText(text: string): string {
  if (!text.includes('\n')) return URL_CREDENTIALS.test(text) ? '' : text
  return text
    .split('\n')
    .map((line) => {
      const m = ASSIGNMENT.exec(line)
      if (!m) return URL_CREDENTIALS.test(line) ? '' : line
      const [, lead = '', key = '', sep = '', value = ''] = m
      if (value.startsWith('${')) return line
      const secret = SECRET_ENV_KEY.test(key) || URL_CREDENTIALS.test(value)
      return secret ? `${lead}${key}${sep}` : line
    })
    .join('\n')
}

/** Env vars keep their names so the form can ask for the values again. */
function redactEnv(env: unknown, omit: ReadonlySet<string>): unknown {
  const hide = (key: string, value: unknown) =>
    SECRET_ENV_KEY.test(key) || omit.has(key.toLowerCase())
      ? ''
      : typeof value === 'string'
        ? redactText(value)
        : value
  if (Array.isArray(env)) {
    return (env as unknown[]).map((row) => {
      if (typeof row === 'string') return redactText(row)
      if (!isRecord(row) || typeof row.key !== 'string') return row
      return { ...row, value: hide(row.key, row.value) }
    })
  }
  if (!isRecord(env)) return typeof env === 'string' ? redactText(env) : env
  return Object.fromEntries(
    Object.entries(env).map(([k, v]) => [k, hide(k, v)]),
  )
}

function redact(value: unknown, omit: ReadonlySet<string>): unknown {
  if (typeof value === 'string') return redactText(value)
  if (Array.isArray(value)) return value.map((v) => redact(v, omit))
  if (!isRecord(value)) return value
  const out: Record<string, unknown> = {}
  for (const [k, v] of Object.entries(value)) {
    if (ENV_CONTAINER.test(k)) out[k] = redactEnv(v, omit)
    else if (SECRET_FIELD.test(k) || omit.has(k.toLowerCase())) continue
    else out[k] = redact(v, omit)
  }
  return out
}

export function redactDraft(
  value: unknown,
  omit: readonly string[] = [],
): unknown {
  return redact(value, new Set(omit.map((n) => n.toLowerCase())))
}

// ref: ccfe38cb50e8
