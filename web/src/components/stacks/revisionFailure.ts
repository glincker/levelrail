import type { StackResultBody, StackResultItem } from '../../types/stacks'

// A failed revision stores either an apply result, {error, result} or
// {error: "rejected", rejected_by, reason} (internal/api/stacks*.go).
export interface StoredRevisionResult extends StackResultBody {
  error?: string
  rejected_by?: string
  reason?: string
  superseded_by?: string
  result?: StackResultBody
}

export interface RevisionFailure {
  rejectedBy?: string
  reason?: string
  superseded: boolean
  error?: string
  items: StackResultItem[]
}

export function revisionFailure(
  stored: StoredRevisionResult | undefined,
): RevisionFailure | null {
  if (!stored) return null
  const apply = stored.result ?? stored
  const items = (apply.results ?? []).filter((r) => r.status === 'failed')
  const rejected = stored.rejected_by !== undefined
  const superseded = stored.superseded_by !== undefined
  const error = rejected || superseded ? undefined : stored.error
  if (!rejected && !superseded && !error && items.length === 0) return null
  return {
    rejectedBy: stored.rejected_by,
    reason: stored.reason,
    superseded,
    error,
    items,
  }
}

// ref: 343e38a52dea
