import type {
  EnvironmentCompare,
  EnvironmentEnvDiffStatus,
  EnvironmentEnvEntry,
} from '../types/environmentCompare'

// Server placeholder for a redacted value; copying it would copy nothing real.
const REDACTED_VALUE = '•'.repeat(8)

export interface CompareRow {
  key: string
  a?: EnvironmentEnvEntry
  b?: EnvironmentEnvEntry
  status: EnvironmentEnvDiffStatus | null
  canCopyToA: boolean
  canCopyToB: boolean
}

function copyable(from?: EnvironmentEnvEntry, to?: EnvironmentEnvEntry) {
  return (
    from !== undefined &&
    !from.secret &&
    !to?.secret &&
    from.value !== REDACTED_VALUE
  )
}

export function buildCompareRows(compare: EnvironmentCompare): CompareRow[] {
  const a = new Map(compare.a.env.map((e) => [e.key, e]))
  const b = new Map(compare.b.env.map((e) => [e.key, e]))
  const status = new Map(compare.diff.map((d) => [d.key, d.status]))
  const keys = [...new Set([...a.keys(), ...b.keys()])].sort()
  return keys.map((key) => {
    const left = a.get(key)
    const right = b.get(key)
    const s = status.get(key) ?? null
    const differs = s !== null && s !== 'masked'
    return {
      key,
      a: left && { ...left, value: left.value ?? '' },
      b: right && { ...right, value: right.value ?? '' },
      status: s,
      canCopyToA: differs && copyable(right, left),
      canCopyToB: differs && copyable(left, right),
    }
  })
}

// ref: 0b28d4fec374
