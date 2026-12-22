import type { ProviderHub } from '@/lib/providerHub'

export type HubAction = 'rotate' | 'update' | 'disconnect' | 'uninstall'

export const HUB_ACTIONS: readonly HubAction[] = [
  'rotate',
  'update',
  'disconnect',
  'uninstall',
]

export function parseHubAction(v: unknown): HubAction | undefined {
  return HUB_ACTIONS.find((a) => a === v)
}

// Running or starting servers still depend on the plugin.
export function activeServerCount(hub: ProviderHub): number {
  return hub.servers.items.filter(
    (s) => s.state !== 'released' && s.state !== 'failed',
  ).length
}

export type HubReason = 'notConnected' | 'readOnly' | 'inUse'

/** Why an action is unavailable, or null when it can run. */
export function hubActionReason(
  hub: ProviderHub,
  action: HubAction,
): HubReason | null {
  const can = {
    rotate: hub.actions.canRotateCredential,
    update: hub.actions.canUpdate,
    disconnect: hub.actions.canDisconnect,
    uninstall: hub.actions.canUninstall,
  }[action]
  if (action === 'uninstall' && activeServerCount(hub) > 0) return 'inUse'
  if (can) return null
  if (action !== 'uninstall' && !hub.credential.stored) return 'notConnected'
  return 'readOnly'
}

/** Update only applies to plugins, uninstall too; builtin providers hide them. */
export function visibleHubActions(hub: ProviderHub): HubAction[] {
  return HUB_ACTIONS.filter(
    (a) => hub.plugin !== null || (a !== 'update' && a !== 'uninstall'),
  )
}

// ref: 7a12385c8248
