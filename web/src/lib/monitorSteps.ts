import type {
  MonitorCapture,
  MonitorStatusRange,
  MonitorStep,
  MonitorStepInput,
  MonitorStepMethod,
} from '../types/monitor'

export const STEP_METHODS: MonitorStepMethod[] = [
  'GET',
  'HEAD',
  'POST',
  'PUT',
  'PATCH',
  'DELETE',
]

export interface StepDraft {
  key: number
  name: string
  method: MonitorStepMethod
  url: string
  headers: string
  clearHeaders: boolean
  body: string
  clearBody: boolean
  expect: string
  contains: string
  json: string
  capture: string
}

export type StepError = 'header' | 'expect' | 'json' | 'capture'

export type BuiltSteps =
  | { ok: true; steps: MonitorStepInput[] }
  | { ok: false; step: number; code: StepError }

export function emptyStep(key: number): StepDraft {
  return {
    key,
    name: `step ${key}`,
    method: 'GET',
    url: '',
    headers: '',
    clearHeaders: false,
    body: '',
    clearBody: false,
    expect: '',
    contains: '',
    json: '',
    capture: '',
  }
}

export function draftsFrom(steps: MonitorStep[] | undefined): StepDraft[] {
  if (!steps?.length) return [emptyStep(1)]
  return steps.map((s, i) => ({
    ...emptyStep(i + 1),
    name: s.name,
    method: s.method ?? 'GET',
    url: s.url,
    expect: (s.expect ?? [])
      .map((r) => (r.min === r.max ? `${r.min}` : `${r.min}-${r.max}`))
      .join(', '),
    contains: s.contains ?? '',
    json: (s.json ?? [])
      .map((c) => (c.equals === undefined ? c.path : `${c.path} = ${c.equals}`))
      .join('\n'),
    capture: (s.capture ?? [])
      .map((c) => `${c.name} = ${c.from}:${c.key}`)
      .join('\n'),
  }))
}

function lines(text: string): string[] {
  return text
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
}

export function parseHeaders(text: string): Record<string, string> | null {
  const out: Record<string, string> = {}
  for (const line of lines(text)) {
    const at = line.indexOf(':')
    if (at <= 0) return null
    out[line.slice(0, at).trim()] = line.slice(at + 1).trim()
  }
  return out
}

function parseExpect(text: string): MonitorStatusRange[] | null {
  const out: MonitorStatusRange[] = []
  for (const part of text.split(',').map((p) => p.trim())) {
    if (part === '') continue
    const m = /^(\d{3})(?:\s*-\s*(\d{3}))?$/.exec(part)
    if (!m) return null
    const min = Number(m[1])
    out.push({ min, max: m[2] ? Number(m[2]) : min })
  }
  return out
}

function parseCapture(line: string): MonitorCapture | null {
  const m = /^([A-Za-z_]\w{0,31})\s*=\s*(json|header|cookie)\s*:\s*(.+)$/.exec(
    line,
  )
  if (!m) return null
  const from = m[2]
  if (from !== 'json' && from !== 'header' && from !== 'cookie') return null
  return { name: m[1] ?? '', from, key: m[3] ?? '' }
}

// Untouched headers and body are left out so the server keeps what it stored.
export function buildSteps(
  drafts: StepDraft[],
  stored: MonitorStep[] | undefined,
): BuiltSteps {
  const steps: MonitorStepInput[] = []
  for (const [i, d] of drafts.entries()) {
    const fail = (code: StepError): BuiltSteps => ({
      ok: false,
      step: i + 1,
      code,
    })
    const before = stored?.find((s) => s.name === d.name)
    const step: MonitorStepInput = {
      name: d.name,
      method: d.method,
      url: d.url.trim(),
    }
    if (d.headers.trim()) {
      const headers = parseHeaders(d.headers)
      if (!headers) return fail('header')
      step.headers = headers
    } else if (d.clearHeaders && before?.header_names?.length) {
      step.headers = {}
    }
    if (d.body) step.body = d.body
    else if (d.clearBody && before?.has_body) step.body = ''
    const expect = parseExpect(d.expect)
    if (!expect) return fail('expect')
    if (expect.length) step.expect = expect
    if (d.contains) step.contains = d.contains
    const json = lines(d.json).map((line) => {
      const at = line.indexOf('=')
      return at < 0
        ? { path: line }
        : {
            path: line.slice(0, at).trim(),
            equals: line.slice(at + 1).trim(),
          }
    })
    if (json.some((c) => !c.path)) return fail('json')
    if (json.length) step.json = json
    const capture: MonitorCapture[] = []
    for (const line of lines(d.capture)) {
      const parsed = parseCapture(line)
      if (!parsed) return fail('capture')
      capture.push(parsed)
    }
    if (capture.length) step.capture = capture
    steps.push(step)
  }
  return { ok: true, steps }
}

// ref: 77e8983efad5
