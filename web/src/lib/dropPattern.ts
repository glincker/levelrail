// Builds a drop-rule pattern (Go RE2) from an error signature template
// (internal/telemetry/logsig.go) and refuses ones that would drop too much.

// Letters and digits every alternative must pin down before lines may be lost.
export const MIN_FIXED_CHARS = 8
// Server limit in bytes (maxPipelinePattern).
const MAX_PATTERN_BYTES = 1024
// Templates are cut at 240 bytes, so one this long may end in half a placeholder.
const CUT_TEMPLATE_BYTES = 236

const PLACEHOLDERS: Record<string, string> = {
  '<uuid>':
    '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}',
  '<ts>': '\\S+(?:\\s+\\S+){0,2}?',
  '<time>': '\\d{2}:\\d{2}:\\d{2}\\S*',
  '<date>': '\\d{4}-\\d{2}-\\d{2}',
  '<email>': '\\S+@\\S+',
  '<ip>': '[0-9a-fA-F.:]+',
  '<hex>': '\\w+',
  '<token>': '[\\w\\-]+',
  '<num>': '-?\\d+(?:\\.\\d+)?[a-z%]{0,3}',
}
// A masked secret can stand for any text, spaces included.
const MASKED = '.{0,200}?'

const SPLIT =
  /(<uuid>|<ts>|<time>|<date>|<email>|<ip>|<hex>|<token>|<num>|\*{3,}|\[redacted[^\]]*\]|\s+)/i

function byteLength(text: string): number {
  return new TextEncoder().encode(text).length
}

export function escapeRE2(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

export function buildDropPattern(template: string): string {
  let text = template.trim()
  if (byteLength(text) >= CUT_TEMPLATE_BYTES) {
    text = text.replace(/<[a-z]*$/, '').trim()
  }
  return text
    .split(SPLIT)
    .map((part, i) => {
      if (i % 2 === 0) return escapeRE2(part)
      if (/^\s+$/.test(part)) return '\\s+'
      return PLACEHOLDERS[part] ?? MASKED
    })
    .join('')
}

// Fewest required letters and digits among the top-level alternatives.
export function fixedTextLength(pattern: string): number {
  const branches: number[] = []
  let count = 0
  let depth = 0
  const token =
    /\\[\s\S]|\[\^?\]?(?:\\[\s\S]|[^\]\\])*\]|\(\?(?:P?<[^>]*>|[a-zA-Z-]*:?)|\{\d*,?\d*\}|[\s\S]/gu
  for (const match of pattern.matchAll(token)) {
    const part = match[0]
    if (part.startsWith('(')) depth++
    else if (part === ')') depth--
    else if (part === '|' && depth === 0) {
      branches.push(count)
      count = 0
    } else if (/^[\p{L}\p{N}]$/u.test(part)) {
      const after = pattern.slice(match.index + part.length)
      if (!/^(?:[?*]|\{0)/.test(after)) count++
    }
  }
  branches.push(count)
  return Math.min(...branches)
}

export type PatternProblem = 'empty' | 'tooBroad' | 'tooLong'

export function patternProblem(pattern: string): PatternProblem | null {
  if (pattern.trim() === '') return 'empty'
  if (byteLength(pattern) > MAX_PATTERN_BYTES) return 'tooLong'
  return fixedTextLength(pattern) < MIN_FIXED_CHARS ? 'tooBroad' : null
}

// ref: 32eda944c215
