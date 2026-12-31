import type { LogLine } from '../hooks/useLogStream'
import { stripAnsiCodes } from './ansi'
import { detectLogLevel, type LogLevel } from './logLevel'

export type LogLevelFilter = 'all' | 'errors' | 'warnings' | 'info' | 'debug'

export interface LogFilter {
  text: string
  stderrOnly: boolean
  level?: LogLevelFilter
}

const FILTER_LEVEL: Record<Exclude<LogLevelFilter, 'all'>, LogLevel> = {
  errors: 'error',
  warnings: 'warn',
  info: 'info',
  debug: 'debug',
}

// Many servers (nginx "[notice]") log to stderr, so a stated level wins.
export function isErrorLine(l: { line: string; stream?: string }): boolean {
  const level = detectLogLevel(l.line)
  return level ? level === 'error' : l.stream === 'stderr'
}

function matchesLevel(l: LogLine, level: LogLevelFilter): boolean {
  if (level === 'all') {
    return true
  }
  if (level === 'errors') {
    return isErrorLine(l)
  }
  return detectLogLevel(l.line) === FILTER_LEVEL[level]
}

/** Splits "-word" exclusions off the search; "--flag" stays literal text. */
export function parseLogQuery(text: string): {
  needle: string
  excluded: string[]
} {
  const excluded: string[] = []
  const rest: string[] = []
  for (const word of text.trim().split(' ')) {
    if (word.length > 1 && word.startsWith('-') && !word.startsWith('--')) {
      excluded.push(word.slice(1).toLowerCase())
    } else {
      rest.push(word)
    }
  }
  return { needle: rest.join(' ').trim(), excluded }
}

export function filterLogLines(lines: LogLine[], filter: LogFilter): LogLine[] {
  const query = parseLogQuery(filter.text)
  const needle = query.needle.toLowerCase()
  const level = filter.level ?? 'all'
  const unfiltered = needle === '' && query.excluded.length === 0
  if (unfiltered && !filter.stderrOnly && level === 'all') {
    return lines
  }
  return lines.filter((l) => {
    if (filter.stderrOnly && l.stream !== 'stderr') {
      return false
    }
    if (!matchesLevel(l, level)) {
      return false
    }
    if (unfiltered) return true
    const text = stripAnsiCodes(l.line).toLowerCase()
    return (
      text.includes(needle) && !query.excluded.some((x) => text.includes(x))
    )
  })
}

export interface ErrorStep {
  id: number
  position: number
  total: number
}

/** The error line after lastId, wrapping to the first; null when there is none. */
export function nextErrorStep(
  lines: LogLine[],
  lastId: number | null,
): ErrorStep | null {
  const errors = lines.filter(isErrorLine)
  // Ids only grow, so a line that left the buffer still orders correctly.
  const after =
    lastId === null ? 0 : errors.findIndex((line) => line.id > lastId)
  const index = Math.max(after, 0)
  const target = errors[index]
  return target
    ? { id: target.id, position: index + 1, total: errors.length }
    : null
}

export function logLinesToText(lines: LogLine[]): string {
  return lines
    .map((l) => {
      const text = stripAnsiCodes(l.line)
      return l.at === undefined
        ? text
        : `${new Date(l.at).toISOString()} ${text}`
    })
    .join('\n')
}

export function logFileName(now: Date, resourceName?: string): string {
  const name = resourceName?.replace(/[^A-Za-z0-9._-]+/g, '-')
  const stamp = now.toISOString().replace(/[:.]/g, '-')
  return `${name ? `${name}-` : ''}logs-${stamp}.txt`
}
