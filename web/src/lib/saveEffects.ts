/** What saving a setting does to what is already running. */
export type SaveEffectKind =
  | 'none'
  | 'live'
  | 'liveWhenPossible'
  | 'replace'
  | 'nextRestart'
  | 'nextDeploy'

export const SAVE_EFFECTS = {
  // application publishedPortDrifted: the container is removed, then created again.
  appPort: 'replace',
  // application publishedPortsDrifted and pinnedPortUnbound.
  appHostPort: 'replace',
  // application publishedPortDrifted compares the bound address.
  appBindAddress: 'replace',
  // application publishedPortsDrifted.
  appPublishedPorts: 'replace',
  // api applyResourcesLiveToReplicas: updates running containers in place.
  // Disk read and write caps also recreate the container: handle them here if added.
  appResources: 'liveWhenPossible',
  // docker UpdateResources treats 0 as unchanged, so a removed limit waits.
  appResourceRemoval: 'nextRestart',
  // application readOnlyRootfsDrifted.
  appReadOnlyRoot: 'replace',
  // application desiredRuntimeOptionsHash does not cover the GPU request.
  appGpu: 'nextRestart',
  // application runtimeOptionsDrifted and shmDrifted.
  appRuntimeOptions: 'replace',
  // application ContainerName hashes only image and restart nonce.
  appVolumes: 'nextRestart',
  // application ContainerName: labels are set at create.
  appLabels: 'nextRestart',
  // application ContainerName: command and entrypoint are set at create.
  appCommand: 'nextRestart',
  // application withReleased and api pendingChanges own what is waiting.
  appEnv: 'nextRestart',
  // application ensureReplicaRunning re-reads probes on every pass.
  appHealth: 'live',
  // application ensureReplicaRunning adds or removes copies only.
  appReplicas: 'live',
  // application planHandoff reads the strategy when a release is replaced.
  appStrategy: 'nextDeploy',
  // application runPreDeployHook runs when a container is created.
  appHooks: 'nextRestart',
  // application sweepRestartPolicy updates the policy in place.
  appRestartPolicy: 'live',
  // Sleep only changes when the app is stopped for being idle.
  appSleep: 'none',
  // api applyResourcesLive updates the running database in place.
  dbLimits: 'liveWhenPossible',
  // api database params stage as pending until a restart.
  dbParameters: 'nextRestart',
  // database portsMatch mismatch leads to replaceContainer.
  dbPublicAccess: 'replace',
  // api handleSetDatabaseVersion: stop, remove, recreate on the same volume.
  dbVersion: 'replace',
} as const satisfies Record<string, SaveEffectKind>

export type SavedSetting = keyof typeof SAVE_EFFECTS

/** Which resource rule a resources form save falls under; the slowest one wins. */
export function resourceSetting(change: {
  readOnlyRoot: boolean
  gpu: boolean
  limitRemoved: boolean
}): SavedSetting {
  if (change.readOnlyRoot) return 'appReadOnlyRoot'
  if (change.gpu) return 'appGpu'
  return change.limitRemoved ? 'appResourceRemoval' : 'appResources'
}

// ref: 5b18cf8a4b25
