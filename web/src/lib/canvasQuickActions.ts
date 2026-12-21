import type { Abilities } from '../hooks/useAbilities'
import type { ProjectTopologyNode } from '../types/projectTopology'

export type CanvasQuickActionKey = 'restart' | 'redeploy' | 'logs' | 'scale'

export interface CanvasQuickAction {
  key: CanvasQuickActionKey
  kind: 'draft' | 'link'
}

// Restart and redeploy have no draft op and no server-side apply step, so
// only the navigation actions exist until the review path can carry them.
export function canvasQuickActions(
  node: Pick<ProjectTopologyNode, 'kind' | 'draft'> | null | undefined,
  // Links need no ability; the slot gates mutating kinds once they exist.
  // eslint-disable-next-line @typescript-eslint/no-unused-vars
  _abilities?: Pick<Abilities, 'can'> | null,
): CanvasQuickAction[] {
  if (!node || node.draft) return []
  if (node.kind === 'app') {
    return [
      { key: 'logs', kind: 'link' },
      { key: 'scale', kind: 'link' },
    ]
  }
  if (node.kind === 'database') return [{ key: 'logs', kind: 'link' }]
  return []
}

// ref: b14b3e080125
