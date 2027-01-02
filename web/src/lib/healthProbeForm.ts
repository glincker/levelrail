import { z } from 'zod'
import type { ServiceProbe } from '../types/appDetail'

const NS_PER_SECOND = 1_000_000_000
const STATUS_TOKEN = /^([1-5]\d{2})(?:-([1-5]\d{2}))?$/

// Mirrors internal/probe.ParseStatusSet so the form rejects what the API would.
export function statusSetError(value: string): string | null {
  const tokens = value.split(/[\s,]+/).filter(Boolean)
  if (tokens.length === 0) return 'Enter a status code or range like 200-399'
  for (const token of tokens) {
    const match = STATUS_TOKEN.exec(token)
    if (!match) {
      return `"${token}" is not a status code or range like 200-399`
    }
    if (match[2] && Number(match[1]) > Number(match[2])) {
      return `Range "${token}" runs backwards, write it low-high`
    }
  }
  return null
}

function positiveNumberIssue(value: string, integer: boolean): boolean {
  if (value === '') return false
  const n = Number(value)
  return !Number.isFinite(n) || n <= 0 || (integer && !Number.isInteger(n))
}

const HEADER_NAME = /^[A-Za-z0-9!#$%&'*+.^_`|~-]+$/

// Mirrors kit/probe's refused list; the server enforces it and the size limits.
const REFUSED_HEADERS = new Set([
  'authorization',
  'proxy-authorization',
  'cookie',
  'set-cookie',
  'x-api-key',
  'x-auth-token',
  'host',
  'connection',
  'content-length',
  'transfer-encoding',
  'upgrade',
  'te',
  'trailer',
])

// The message is a probeForm.headerError key, translated by the field.
function headerProblem(
  name: string,
  value: string,
  seen: Set<string>,
): 'name' | 'refused' | 'duplicate' | 'value' | null {
  if (!HEADER_NAME.test(name)) return 'name'
  const lower = name.toLowerCase()
  if (REFUSED_HEADERS.has(lower)) return 'refused'
  if (seen.has(lower)) return 'duplicate'
  seen.add(lower)
  // eslint-disable-next-line no-control-regex
  return /[\x00-\x08\x0a-\x1f\x7f]/.test(value) ? 'value' : null
}

export const probeSchema = z
  .object({
    enabled: z.boolean(),
    useExec: z.boolean(),
    useTcp: z.boolean(),
    path: z.string().trim(),
    https: z.boolean(),
    host: z.string().trim(),
    headers: z.array(z.object({ name: z.string().trim(), value: z.string() })),
    tlsSkipVerify: z.boolean(),
    followRedirects: z.boolean(),
    expectedStatus: z.string().trim(),
    execCommand: z.string().trim(),
    intervalSeconds: z.string().trim(),
    timeoutSeconds: z.string().trim(),
    failures: z.string().trim(),
    port: z.string().trim(),
  })
  .superRefine((data, ctx) => {
    if (!data.enabled) return
    const issue = (path: string, message: string) =>
      ctx.addIssue({ code: 'custom', message, path: [path] })

    if (data.useTcp) {
      // A TCP connect needs no path or command.
    } else if (data.useExec) {
      if (!data.execCommand) issue('execCommand', 'Command is required')
    } else {
      if (!data.path) issue('path', 'Path is required')
      else if (!data.path.startsWith('/'))
        issue('path', 'Path must start with /')
      if (data.host && /[\s/]/.test(data.host)) {
        issue('host', 'Host must be a bare hostname or host:port')
      }
      const seen = new Set<string>()
      data.headers.forEach(({ name, value }, i) => {
        if (!name && !value) return
        const message = headerProblem(name, value, seen)
        if (message) {
          ctx.addIssue({
            code: 'custom',
            message,
            path: ['headers', i, 'name'],
          })
        }
      })
      if (data.tlsSkipVerify && !data.https) {
        issue('tlsSkipVerify', 'Skipping TLS verification needs HTTPS')
      }
      if (data.expectedStatus) {
        const err = statusSetError(data.expectedStatus)
        if (err) issue('expectedStatus', err)
      }
    }
    if (
      !data.useExec &&
      (positiveNumberIssue(data.port, true) || Number(data.port) > 65535)
    ) {
      issue('port', 'Port must be a whole number from 1 to 65535')
    }
    if (positiveNumberIssue(data.intervalSeconds, false)) {
      issue('intervalSeconds', 'Interval must be a positive number of seconds')
    }
    if (positiveNumberIssue(data.timeoutSeconds, false)) {
      issue('timeoutSeconds', 'Timeout must be a positive number of seconds')
    }
    if (positiveNumberIssue(data.failures, true)) {
      issue('failures', 'Failure threshold must be a positive whole number')
    }
  })

export type ProbeFormValues = z.infer<typeof probeSchema>

// An argv of the ["/bin/sh", "-c", script] shape edits as its script;
// any other argv edits as its space-joined words, a shell command only once edited.
export function execToCommand(exec: string[] | undefined): string {
  if (!exec || exec.length === 0) return ''
  if (
    exec.length === 3 &&
    (exec[0] === '/bin/sh' || exec[0] === 'sh') &&
    exec[1] === '-c'
  ) {
    return exec[2] ?? ''
  }
  return exec.join(' ')
}

function secondsField(ns?: number): string {
  return ns && ns > 0 ? String(ns / NS_PER_SECOND) : ''
}

export function toProbeFieldValues(
  probe?: ServiceProbe | null,
): ProbeFormValues {
  return {
    enabled: !!probe,
    useExec: !!probe?.exec?.length,
    useTcp: !!probe?.tcp,
    path: probe?.path ?? '',
    https: probe?.scheme === 'https',
    host: probe?.host ?? '',
    headers: Object.entries(probe?.headers ?? {}).map(([name, value]) => ({
      name,
      value,
    })),
    tlsSkipVerify: probe?.tls_skip_verify ?? false,
    followRedirects: probe?.follow_redirects ?? true,
    expectedStatus: probe?.expected_status ?? '',
    execCommand: execToCommand(probe?.exec),
    intervalSeconds: secondsField(probe?.interval),
    timeoutSeconds: secondsField(probe?.timeout),
    failures:
      probe?.failures && probe.failures > 0 ? String(probe.failures) : '',
    port: probe?.port ? String(probe.port) : '',
  }
}

type StoredProbe = ServiceProbe & { platform?: boolean }

function probeKind(tcp?: boolean, exec?: boolean): 'tcp' | 'exec' | 'http' {
  if (tcp) return 'tcp'
  return exec ? 'exec' : 'http'
}

// stored is the saved probe: what the form cannot show is carried over from it.
export function toProbe(
  values: ProbeFormValues,
  stored?: StoredProbe | null,
): StoredProbe | null {
  if (!values.enabled) return null
  const kind = probeKind(values.useTcp, values.useExec)
  const same =
    stored && probeKind(stored.tcp, !!stored.exec?.length) === kind
      ? stored
      : null
  const command = values.execCommand.trim()
  const keptExec =
    same?.exec?.length && command === execToCommand(same.exec).trim()
      ? same.exec
      : null
  const headers = Object.fromEntries(
    values.headers
      .filter((h) => h.name.trim())
      .map((h) => [h.name.trim(), h.value]),
  )
  const probe: StoredProbe = values.useTcp
    ? { path: '', tcp: true }
    : values.useExec
      ? { path: '', exec: keptExec ?? ['/bin/sh', '-c', command] }
      : {
          path: values.path.trim(),
          follow_redirects: values.followRedirects,
          ...(values.https ? { scheme: 'https' as const } : {}),
          ...(values.https && values.tlsSkipVerify
            ? { tls_skip_verify: true }
            : {}),
          ...(values.host ? { host: values.host.trim() } : {}),
          ...(Object.keys(headers).length > 0 ? { headers } : {}),
          ...(values.expectedStatus
            ? { expected_status: values.expectedStatus.trim() }
            : {}),
        }
  if (same?.platform && (kind !== 'exec' || keptExec)) probe.platform = true
  if (kind !== 'exec' && values.port !== '') probe.port = Number(values.port)
  if (values.intervalSeconds !== '') {
    probe.interval = Math.round(Number(values.intervalSeconds) * NS_PER_SECOND)
  }
  if (values.timeoutSeconds !== '') {
    probe.timeout = Math.round(Number(values.timeoutSeconds) * NS_PER_SECOND)
  }
  if (values.failures !== '')
    probe.failures = Math.round(Number(values.failures))
  return probe
}

// Short human summary of a saved probe for the card's "Currently:" line.
export function describeProbe(probe: ServiceProbe): string {
  if (probe.tcp) {
    return probe.port
      ? `TCP connect to port ${probe.port}`
      : 'TCP connect to the service port'
  }
  if (probe.exec?.length) return `exec ${execToCommand(probe.exec)}`
  const scheme = probe.scheme ?? 'http'
  const status = probe.expected_status ?? '200-299'
  const port = probe.port ? ` on port ${probe.port}` : ''
  return `${scheme.toUpperCase()} ${probe.path}${port}, expects ${status}`
}
