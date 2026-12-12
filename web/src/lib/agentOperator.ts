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

// The server names the holding agent on every parked agent action and on nothing else.
export function isAgentHeld(a: DeployApprovalResource): boolean {
  return Boolean(a.held_agent_id)
}

// ref: aebc94fbfef4
