import type { InboxEntry } from '../../lib/inboxEntries'

// Phone triage snooze; the server accepts any Go duration string.
export const INBOX_SNOOZE_DURATION: string =
  (import.meta.env.VITE_INBOX_SNOOZE_DURATION as string | undefined) ?? '1h'

export interface AlertScope {
  ruleId: string
  app: string
  node: string
}

// The alert groupKey is rule|app|node|resource|event, so the scope needs no extra lookup.
export function isFiringAlert(e: InboxEntry): boolean {
  return e.kind === 'alert' && !e.archived && !e.resolved
}

export function alertScope(e: InboxEntry): AlertScope | null {
  if (e.kind !== 'alert' || e.archived || e.resolved || !e.groupKey) return null
  const [ruleId = '', app = '', node = ''] = e.groupKey.split('|')
  // Never rule-wide: a silence needs an app or node to bound it.
  return ruleId && (app || node) ? { ruleId, app, node } : null
}

// Unlike alertScope this keeps resolved rows, so a filter by app shows history too.
export function entryApp(e: InboxEntry): string | null {
  if (e.kind !== 'alert' || !e.groupKey) return null
  return e.groupKey.split('|')[1] || null
}

// ref: cc7b10ad492b
