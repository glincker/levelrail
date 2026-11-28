import type { ControlPlanePolicy, PlacementNode } from '../queries/buildRunners'

export const CONTROL_PLANE = 'control_plane'

// Listed nodes by position, then the rest, so every node has a visible rank.
export function initialOrder(nodes: readonly PlacementNode[]): string[] {
  const listed = nodes
    .filter((n) => n.listed)
    .sort((a, b) => a.position - b.position)
  const rest = nodes.filter((n) => !n.listed)
  return [...listed, ...rest].map((n) => n.id)
}

// The control plane only ranks in the order when it is treated as a normal node.
export function payloadOrder(
  ids: readonly string[],
  policy: ControlPlanePolicy,
): string[] {
  return policy === 'allow'
    ? [...ids]
    : ids.filter((id) => id !== CONTROL_PLANE)
}

export function moveId(
  ids: readonly string[],
  from: number,
  to: number,
): string[] {
  if (from === to || from < 0 || to < 0 || from >= ids.length) return [...ids]
  const next = [...ids]
  const moved = next.splice(from, 1)
  next.splice(Math.min(to, next.length), 0, ...moved)
  return next
}
