import type {
  BuildGuardrailNode,
  BuildLimitField,
  BuildLimitsRequest,
} from '../../queries/buildPerformance'

export const LIMIT_FIELDS: readonly BuildLimitField[] = [
  'max_concurrent',
  'memory_mb',
  'cpu_millis',
  'timeout_seconds',
]

export interface GuardrailChange {
  field: BuildLimitField
  /** 0 means no limit today. */
  from: number
  to: number
  /** The server whose safe value is the lowest. */
  server: string
}

const usable = (n: BuildGuardrailNode) => n.known && !n.envelope.exhausted

/** Limits are global, so each unsafe field gets the lowest safe value of the servers that can be judged. */
export function guardrailChanges(
  nodes: BuildGuardrailNode[],
): GuardrailChange[] {
  const servers = nodes.filter(usable)
  return LIMIT_FIELDS.flatMap((field) => {
    const unsafe = servers.find((n) =>
      n.findings?.some((f) => f.field === field && f.level === 'danger'),
    )
    if (!unsafe) return []
    const from = unsafe.effective[field]
    // A safe value of 0 would be saved as "no limit".
    const lowest = servers
      .filter((n) => n.envelope[field] > 0)
      .sort((a, b) => a.envelope[field] - b.envelope[field])
      .at(0)
    if (!lowest) return []
    const to = lowest.envelope[field]
    // Never raise a limit: lowering another field already resolves this one.
    if (from > 0 && to >= from) return []
    return [{ field, from, to, server: lowest.name }]
  })
}

export function changesToRequest(
  changes: GuardrailChange[],
): BuildLimitsRequest {
  return Object.fromEntries(changes.map((c) => [c.field, c.to]))
}

// ref: 09f4fb8f40fd
