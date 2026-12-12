import type { LogLine } from '../hooks/useLogStream'
import { isErrorLine } from './logFilter'
import { detectLogLevel } from './logLevel'

export interface LevelBucket {
  /** 1-based positions within the given lines. */
  from: number
  to: number
  errors: number
  warnings: number
  /** First error in the bucket, else first warning. */
  targetId: number | null
}

type Hit = 'error' | 'warn' | 'other'

// Line objects survive appends, so each line is only classified once.
const cache = new WeakMap<LogLine, Hit>()

function classify(line: LogLine): Hit {
  let hit = cache.get(line)
  if (hit === undefined) {
    hit = isErrorLine(line)
      ? 'error'
      : detectLogLevel(line.line) === 'warn'
        ? 'warn'
        : 'other'
    cache.set(line, hit)
  }
  return hit
}

export function bucketLogLevels(
  lines: LogLine[],
  maxBuckets: number,
): LevelBucket[] {
  const count = Math.min(lines.length, maxBuckets)
  const buckets: LevelBucket[] = []
  for (let b = 0; b < count; b++) {
    const start = Math.floor((b * lines.length) / count)
    const end = Math.floor(((b + 1) * lines.length) / count)
    let errors = 0
    let warnings = 0
    let firstError: number | null = null
    let firstWarning: number | null = null
    for (const line of lines.slice(start, end)) {
      const hit = classify(line)
      if (hit === 'error') {
        errors++
        firstError ??= line.id
      } else if (hit === 'warn') {
        warnings++
        firstWarning ??= line.id
      }
    }
    buckets.push({
      from: start + 1,
      to: end,
      errors,
      warnings,
      targetId: firstError ?? firstWarning,
    })
  }
  return buckets
}
