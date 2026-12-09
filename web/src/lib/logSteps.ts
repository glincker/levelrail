import type { LogLine } from '../hooks/useLogStream'
import { stripAnsiCodes } from './ansi'
import { isErrorLine } from './logFilter'

export type LogStepStatus =
  'running' | 'done' | 'cached' | 'failed' | 'canceled' | 'unknown'

export interface LogStepGroup {
  key: string
  /** Null for output that belongs to no step; it is never folded. */
  label: string | null
  status: LogStepStatus
  durationSec?: number
  hasError: boolean
  lines: LogLine[]
}

type Marker = Extract<LogStepStatus, 'done' | 'cached' | 'failed' | 'canceled'>

interface ParsedLine {
  stepId?: string
  label?: string
  legacyLabel?: string
  legacyEnd: boolean
  marker?: Marker
  seconds?: number
  failedLegacy: boolean
}

const BUILDKIT = /^#(\d+)(?:\s+(.*))?$/
const NOT_A_LABEL = /^(DONE|CACHED|ERROR|CANCELED|\d|sha256:|extracting\s)/
const LEGACY = /^Step \d+\/\d+\s*:\s*.*$/

// Streams re-group on every new line, so each line is parsed only once.
const parsedCache = new WeakMap<LogLine, ParsedLine>()

function parseLine(l: LogLine): ParsedLine {
  const cached = parsedCache.get(l)
  if (cached) return cached
  const text = stripAnsiCodes(l.line).trim()
  const out: ParsedLine = { legacyEnd: false, failedLegacy: false }
  const bk = BUILDKIT.exec(text)
  if (bk?.[1]) {
    out.stepId = bk[1]
    const rest = bk[2] ?? ''
    const done = /^DONE\s+(\d+(?:\.\d+)?)s\b/.exec(rest)
    const elapsed = /^(\d+\.\d+)(\s|$)/.exec(rest)
    if (done?.[1]) {
      out.marker = 'done'
      out.seconds = Number(done[1])
    } else if (/^CACHED\b/.test(rest)) out.marker = 'cached'
    else if (/^ERROR\b/.test(rest)) out.marker = 'failed'
    else if (/^CANCELED\b/.test(rest)) out.marker = 'canceled'
    else if (elapsed?.[1]) out.seconds = Number(elapsed[1])
    if (rest !== '' && !NOT_A_LABEL.test(rest)) out.label = rest
  } else if (LEGACY.test(text)) {
    out.legacyLabel = text
  } else {
    out.legacyEnd = /^Successfully (built|tagged)\b/.test(text)
    out.failedLegacy = /returned a non-zero code/.test(text)
  }
  parsedCache.set(l, out)
  return out
}

/** Groups lines by build step, gathering interleaved BuildKit output. */
export function groupLogSteps(
  lines: readonly LogLine[],
  finished: boolean,
): LogStepGroup[] {
  const groups: LogStepGroup[] = []
  const byStep = new Map<string, LogStepGroup>()
  let legacy: LogStepGroup | null = null

  const open = (key: string, label: string | null): LogStepGroup => {
    const group: LogStepGroup = {
      key,
      label,
      status: label === null ? 'unknown' : 'running',
      hasError: false,
      lines: [],
    }
    groups.push(group)
    return group
  }

  for (const l of lines) {
    const p = parseLine(l)
    let group: LogStepGroup | undefined
    if (p.stepId !== undefined) {
      legacy = null
      group = byStep.get(p.stepId)
      if (!group && p.label !== undefined) {
        group = open(`step-${p.stepId}`, p.label)
        byStep.set(p.stepId, group)
      }
    } else if (p.legacyLabel !== undefined) {
      if (legacy?.status === 'running') legacy.status = 'done'
      legacy = open(`legacy-${l.id}`, p.legacyLabel)
      group = legacy
    } else if (p.legacyEnd) {
      if (legacy?.status === 'running') legacy.status = 'done'
      legacy = null
    } else if (legacy) {
      group = legacy
      if (p.failedLegacy) legacy.status = 'failed'
    }
    if (!group) {
      const last = groups[groups.length - 1]
      group = last && last.label === null ? last : open(`out-${l.id}`, null)
    }
    group.lines.push(l)
    if (group.label === null) continue
    if (p.marker) group.status = p.marker
    if (p.seconds !== undefined) {
      group.durationSec = Math.max(group.durationSec ?? 0, p.seconds)
    }
    if (isErrorLine(l)) group.hasError = true
  }

  for (const g of groups) {
    if (g.label === null) continue
    if (finished && g.status === 'running') g.status = 'unknown'
    if (g.durationSec === undefined && g.status !== 'cached') {
      const from = g.lines[0]?.at
      const to = g.lines[g.lines.length - 1]?.at
      if (from !== undefined && to !== undefined && to > from) {
        g.durationSec = (to - from) / 1000
      }
    }
  }
  return groups
}

export function stepOpenByDefault(g: LogStepGroup): boolean {
  if (g.status === 'failed' || g.status === 'running') return true
  return g.status === 'unknown' && g.hasError
}

/** The line a failed build should open on: its first error, else the marker. */
export function firstFailureLine(
  groups: readonly LogStepGroup[],
): LogLine | undefined {
  const failed = groups.find((g) => g.status === 'failed')
  return failed?.lines.find(isErrorLine) ?? failed?.lines.at(-1)
}

// ref: 760e674b9024
