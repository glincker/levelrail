// What the routes table, the problems list and the dialogs pass around.
import type { RouteRow } from './proxyModel'

export type RouteActionKind =
  'cli' | 'check' | 'edit' | 'renew' | 'retry' | 'remove'

// Snapshot of the route as it was shown, so a later change blocks the action.
export interface RouteAction {
  kind: RouteActionKind
  row: RouteRow
}

export function sameRoute(a: RouteRow, b: RouteRow | undefined): boolean {
  return (
    b !== undefined &&
    a.type === b.type &&
    a.app === b.app &&
    a.target === b.target
  )
}

// ref: f7e37446ae68
