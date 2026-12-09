import type { MaskingRule } from '../../../queries/databaseMasking'

export interface DraftRule extends Required<MaskingRule> {
  id: number
}

export const DEFAULT_SCHEMA = 'public'

export function toDraft(rules: MaskingRule[]): DraftRule[] {
  return rules.map((r, id) => ({
    id,
    schema: r.schema ?? DEFAULT_SCHEMA,
    table: r.table,
    column: r.column,
    transform: r.transform,
    value: r.value ?? '',
  }))
}

// The server refuses a value on any transform other than fixed.
export function toWire(rows: DraftRule[]): MaskingRule[] {
  return rows.map((r) => ({
    schema: r.schema.trim() || DEFAULT_SCHEMA,
    table: r.table.trim(),
    column: r.column.trim(),
    transform: r.transform,
    ...(r.transform === 'fixed' && r.value ? { value: r.value } : {}),
  }))
}

const target = (r: MaskingRule) =>
  JSON.stringify([r.schema ?? DEFAULT_SCHEMA, r.table, r.column])

const exact = (r: MaskingRule) =>
  JSON.stringify([target(r), r.transform, r.value ?? ''])

export function draftProblem(
  rules: MaskingRule[],
): 'incomplete' | 'duplicate' | null {
  if (rules.some((r) => !r.table || !r.column)) return 'incomplete'
  return new Set(rules.map(target)).size === rules.length ? null : 'duplicate'
}

/** True when a saved rule is dropped or changed, so less data would be masked. */
export function weakens(saved: MaskingRule[], next: MaskingRule[]): boolean {
  const have = new Set(next.map(exact))
  return saved.some((r) => !have.has(exact(r)))
}

export function sameRules(a: MaskingRule[], b: MaskingRule[]): boolean {
  return a.length === b.length && !weakens(a, b) && !weakens(b, a)
}

// ref: fd6ef7a20b0f
