import type { Abilities } from '../hooks/useAbilities'
import type { ProjectTopologyNode } from '../types/projectTopology'

export type CanvasQuickActionKey = 'restart' | 'redeploy' | 'logs' | 'scale'

export interface CanvasQuickAction {
  key: CanvasQuickActionKey
  kind: 'draft' | 'link'
}

// Restart and redeploy only queue a draft op; the same abilities as the app
// page gate them, and the server still decides at apply time.
export function canvasQuickActions(
  node: Pick<ProjectTopologyNode, 'kind' | 'draft'> | null | undefined,
  abilities?: Pick<Abilities, 'can'> | null,
): CanvasQuickAction[] {
  if (!node || node.draft) return []
  if (node.kind === 'app') {
    const out: CanvasQuickAction[] = []
    // The server gates restart on the deploy ability, so the canvas does too.
    if (abilities?.can('deploy')) out.push({ key: 'restart', kind: 'draft' })
    if (abilities?.can('deploy')) out.push({ key: 'redeploy', kind: 'draft' })
    out.push({ key: 'logs', kind: 'link' }, { key: 'scale', kind: 'link' })
    return out
  }
  if (node.kind === 'database') return [{ key: 'logs', kind: 'link' }]
  return []
}
// ref: b14b3e080125
