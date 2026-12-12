import type { AgentUndo } from '../queries/agentTimeline'
import type { DeployApprovalResource } from '../types/deployApproval'

export type UndoLink =
  { to: '/apps/$name'; name: string } | { to: '/apps'; name?: undefined }

// Rollback lands on the app's page, a restore on the apps list that holds recently deleted.
export function undoLink(undo: AgentUndo | undefined): UndoLink | null {
  if (!undo) return null
  if (undo.kind === 'restore') return { to: '/apps' }
  const m = /^\/api\/v1\/apps\/([^/]+)\//.exec(undo.path)
  const name = m?.[1]
  return name ? { to: '/apps/$name', name: decodeURIComponent(name) } : null
}

const HELD_REASON = /^over the daily cap of \d+ \w+s$/

// A parked agent action is the only token approval that carries the cap text as its reason.
export function isAgentHeld(a: DeployApprovalResource): boolean {
  return a.requested_by_type === 'token' && HELD_REASON.test(a.reason ?? '')
}

// ref: aebc94fbfef4
