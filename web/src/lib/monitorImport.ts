import type { CreateMonitorInput, MonitorStatusRange } from '../types/monitor'

/** Reads an Uptime Kuma backup or an UptimeRobot getMonitors response. */

export type ImportSkipReason =
  'type' | 'inverted' | 'target' | 'method' | 'credentials' | 'duplicate'

export type ImportedMonitor = CreateMonitorInput & {
  method?: string
  contains?: string
  expect?: MonitorStatusRange[]
  enabled?: boolean
}

export interface ImportPlan {
  monitors: ImportedMonitor[]
  skipped: { name: string; reason: ImportSkipReason }[]
  /** Monitors whose headers or login were left out. */
  stripped: string[]
}

type Raw = Record<string, unknown>

const MIN_INTERVAL = 60
const TIMEOUT_MS = 5000
const METHODS = new Set(['GET', 'HEAD', 'POST', 'PUT'])
const ROBOT_KINDS: Record<number, string> = {
  1: 'http',
  2: 'keyword',
  3: 'ping',
  4: 'port',
}

const isRaw = (v: unknown): v is Raw =>
  typeof v === 'object' && v !== null && !Array.isArray(v)
const str = (v: unknown) => (typeof v === 'string' ? v.trim() : '')
const num = (v: unknown) => Number(v) || 0

function statusRanges(v: unknown): MonitorStatusRange[] | undefined {
  if (!Array.isArray(v)) return undefined
  const out = v.flatMap((entry) => {
    const [min, max] = str(entry).split('-').map(Number)
    return min ? [{ min, max: max || min }] : []
  })
  return out.length > 0 ? out : undefined
}

interface Source {
  name: string
  kind: string
  url: string
  host: string
  port: number
  interval: number
  method: string
  keyword: string
  inverted: boolean
  expect?: MonitorStatusRange[]
  paused: boolean
  stripped: boolean
}

function fromKuma(m: Raw): Source {
  return {
    name: str(m.name),
    kind: str(m.type),
    url: str(m.url),
    host: str(m.hostname),
    port: num(m.port),
    interval: num(m.interval),
    method: str(m.method).toUpperCase(),
    keyword: str(m.keyword),
    inverted: m.invertKeyword === true || m.upsideDown === true,
    expect: statusRanges(m.accepted_statuscodes),
    paused: m.active === false || m.active === 0,
    stripped: Boolean(str(m.headers) || str(m.basic_auth_user)),
  }
}

function fromRobot(m: Raw): Source {
  const kind = ROBOT_KINDS[num(m.type)] ?? 'other'
  const url = str(m.url)
  return {
    name: str(m.friendly_name),
    kind,
    url: kind === 'http' || kind === 'keyword' ? url : '',
    host: kind === 'ping' || kind === 'port' ? url : '',
    port: num(m.port),
    interval: num(m.interval),
    method: '',
    keyword: str(m.keyword_value),
    // keyword_type 1 alerts when the text appears, which cannot be expressed here.
    inverted: kind === 'keyword' && num(m.keyword_type) === 1,
    paused: m.status === 0,
    stripped: Boolean(str(m.http_username)),
  }
}

function sources(data: unknown): Source[] | null {
  if (!isRaw(data)) return null
  const kuma = data.monitorList
  if (kuma !== undefined) {
    const list = Array.isArray(kuma)
      ? kuma
      : isRaw(kuma)
        ? Object.values(kuma)
        : []
    return list.filter(isRaw).map(fromKuma)
  }
  if (Array.isArray(data.monitors)) {
    return data.monitors.filter(isRaw).map(fromRobot)
  }
  return null
}

function convert(s: Source): ImportedMonitor | ImportSkipReason {
  const base = {
    name: s.name,
    interval_seconds: Math.max(MIN_INTERVAL, Math.round(s.interval)),
    timeout_ms: TIMEOUT_MS,
    ...(s.paused ? { enabled: false } : {}),
  }
  if (s.inverted) return 'inverted'
  if (!s.name) return 'target'
  if (s.kind === 'http' || s.kind === 'keyword') {
    let url: URL
    try {
      url = new URL(s.url)
    } catch {
      return 'target'
    }
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return 'target'
    if (url.username || url.password) return 'credentials'
    if (s.method && !METHODS.has(s.method)) return 'method'
    return {
      ...base,
      kind: 'http',
      url: s.url,
      ...(s.method && s.method !== 'GET' ? { method: s.method } : {}),
      ...(s.kind === 'keyword' && s.keyword ? { contains: s.keyword } : {}),
      ...(s.expect ? { expect: s.expect } : {}),
    }
  }
  if (s.kind === 'port' || s.kind === 'tcp') {
    if (!s.host || s.port < 1 || s.port > 65535) return 'target'
    return { ...base, kind: 'tcp', host: s.host, port: s.port }
  }
  if (s.kind === 'ping' || s.kind === 'dns') {
    return s.host ? { ...base, kind: s.kind, host: s.host } : 'target'
  }
  return 'type'
}

/** planMonitorImport returns null when the text is not a supported export. */
export function planMonitorImport(
  text: string,
  existingNames: readonly string[],
): ImportPlan | null {
  let data: unknown
  try {
    data = JSON.parse(text)
  } catch {
    return null
  }
  const list = sources(data)
  if (!list) return null
  const seen = new Set(existingNames.map((n) => n.toLowerCase()))
  const plan: ImportPlan = { monitors: [], skipped: [], stripped: [] }
  for (const s of list) {
    const key = s.name.toLowerCase()
    const got = seen.has(key) ? 'duplicate' : convert(s)
    if (typeof got === 'string') {
      plan.skipped.push({ name: s.name, reason: got })
      continue
    }
    seen.add(key)
    plan.monitors.push(got)
    if (s.stripped) plan.stripped.push(s.name)
  }
  return plan
}

// ref: 422c4a80a40a
