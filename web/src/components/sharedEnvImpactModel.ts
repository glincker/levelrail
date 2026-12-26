import type { SharedEnvScope, SharedEnvVar } from '../queries/sharedEnv'

// Layers are listed lowest precedence first, matching the server's own merge.
export interface SharedEnvLayer {
  scope: SharedEnvScope
  id: string
}

export interface SharedEnvImpact {
  added: string[]
  removed: string[]
  changed: string[]
}

export function sharedEnvLayers(input: {
  orgId?: string
  projectId?: string
  environmentId?: string
}): SharedEnvLayer[] {
  const layers: SharedEnvLayer[] = []
  if (input.projectId && input.orgId) {
    layers.push({ scope: 'organization', id: input.orgId })
  }
  if (input.projectId) {
    layers.push({ scope: 'project', id: input.projectId })
  }
  if (input.environmentId) {
    layers.push({ scope: 'environment', id: input.environmentId })
  }
  return layers
}

function resolve(
  layers: SharedEnvLayer[],
  vars: Map<string, SharedEnvVar[]>,
  own: Set<string>,
) {
  const out = new Map<string, { layer: string; v: SharedEnvVar }>()
  for (const l of layers) {
    const layer = `${l.scope}:${l.id}`
    for (const v of vars.get(layer) ?? []) {
      if (!own.has(v.key)) out.set(v.key, { layer, v })
    }
  }
  return out
}

export function diffSharedEnv(
  before: SharedEnvLayer[],
  after: SharedEnvLayer[],
  vars: Map<string, SharedEnvVar[]>,
  ownKeys: string[],
): SharedEnvImpact {
  const own = new Set(ownKeys)
  const from = resolve(before, vars, own)
  const to = resolve(after, vars, own)
  const changed: string[] = []
  for (const [key, a] of from) {
    const b = to.get(key)
    if (!b || a.layer === b.layer) continue
    // Secret values are never sent to the browser, so a new source counts.
    if (a.v.secret || b.v.secret || a.v.value !== b.v.value) changed.push(key)
  }
  return {
    added: [...to.keys()].filter((k) => !from.has(k)).sort(),
    removed: [...from.keys()].filter((k) => !to.has(k)).sort(),
    changed: changed.sort(),
  }
}

// ref: b03376974d71
