import type { AuditLogEntry } from '../queries/auditLog'
import type { Deployment } from '../types/deployment'

export type ActorKind = 'agent' | 'token' | 'user' | 'other'

export function actorKind(e: AuditLogEntry): ActorKind {
  if (e.agent_name) return 'agent'
  if (e.actor_type === 'token') return 'token'
  if (e.actor_type === 'user') return 'user'
  return 'other'
}

// The audit search is a substring match, so "web" would also return "web2" rows.
export function appChanges(
  entries: readonly AuditLogEntry[],
  app: string,
): AuditLogEntry[] {
  const base = `/api/v1/apps/${encodeURIComponent(app)}`
  return entries.filter(
    (e) =>
      e.method !== 'GET' && (e.path === base || e.path.startsWith(`${base}/`)),
  )
}

export function deployProgress(d: Deployment) {
  const steps = d.steps
  if (!steps) return null
  const step =
    steps.items?.find((s) => s.state === 'running')?.name ?? steps.failing_step
  const total = steps.total ?? steps.done + steps.running + steps.failed
  return total > 0 ? { done: steps.done, total, step } : null
}

// ref: 2b30ac4d5fd1
