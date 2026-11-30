export type GuideRoute = 'reachable' | 'local' | 'firewalled' | 'cloud'
export type Answer = 'yes' | 'no' | 'unsure'

// Local on this machine wins, then reachable, then a dial-out agent.
export function recommendRoute(
  reachable: Answer,
  local: Answer,
): Exclude<GuideRoute, 'cloud'> | null {
  if (local === 'yes') return 'local'
  if (reachable === 'yes') return 'reachable'
  if (reachable === 'no') return 'firewalled'
  return null
}
