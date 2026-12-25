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

export interface HeldTarget {
  path: string
  provider?: string
  // Null means the provider's default account.
  connection?: string | null
}

// A held repository write carries its provider and account as the path's query.
export function heldTarget(a: DeployApprovalResource): HeldTarget {
  const full = a.held_path ?? ''
  const at = full.indexOf('?')
  const query = new URLSearchParams(at < 0 ? '' : full.slice(at))
  const provider = query.get('provider')
  if (!provider) return { path: full }
  const connection = query.get('connection')
  return {
    path: full.slice(0, at),
    provider,
    connection: connection === 'default' ? null : (connection ?? undefined),
  }
}

// ref: aebc94fbfef4
