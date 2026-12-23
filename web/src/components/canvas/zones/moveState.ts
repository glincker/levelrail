import type { NodeMove, NodeMovePhase } from '../../../types/nodeMoves'

// The server refuses a cancel once the new copy may have been placed.
const CANCELABLE: NodeMovePhase[] = [
  'preflight',
  'prepull',
  'stop_source',
  'copy_volumes',
]

export function canCancelMove(move: NodeMove): boolean {
  return move.status === 'running' && CANCELABLE.includes(move.phase)
}

// A cancelled move ends as rolled_back, which would otherwise read as a fault.
export function wasCancelled(move: NodeMove): boolean {
  return move.status === 'rolled_back' && move.cancel_requested === true
}

// ref: 599abb272350
