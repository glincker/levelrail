// What copying one function's limits to another would change.

import type { FunctionSettings } from '../queries/functionControls'

export const COPY_FIELDS = ['timeout', 'concurrency', 'memory'] as const
export type CopyField = (typeof COPY_FIELDS)[number]

export interface CopyChange {
  field: CopyField
  from: number
  to: number
}

export type CopyBlock = 'swap' | 'protected' | 'environment'

export interface CopyPlanRow {
  name: string
  changes: CopyChange[]
  /** Set when the function's settings could not be read. */
  error?: string
  /** Set when the memory limit cannot be changed, so the function is left alone. */
  blocked?: CopyBlock
}

/** Swap is memory plus swap combined, so it cannot sit below the memory limit. */
export function swapRefuses(swap: number | undefined, memory: number): boolean {
  return Boolean(swap) && (memory === 0 || (swap ?? 0) < memory)
}

export function settingValue(s: FunctionSettings, field: CopyField): number {
  if (field === 'timeout') return s.request_timeout_seconds
  if (field === 'concurrency') return s.max_concurrency
  return s.memory_bytes
}

export function settingChanges(
  source: FunctionSettings,
  target: FunctionSettings,
  fields: readonly CopyField[],
): CopyChange[] {
  return fields
    .map((field) => ({
      field,
      from: settingValue(target, field),
      to: settingValue(source, field),
    }))
    .filter((c) => c.from !== c.to)
}

// ref: 63e1e46f1b4e
