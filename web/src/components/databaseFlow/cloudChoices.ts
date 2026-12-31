import type { NodeProviderResource } from '../../types/nodeProvision'

// Display order for the providers the API returns; unknown ones are appended.
const WANTED = ['aws', 'azure', 'gcp', 'oracle', 'hetzner', 'digitalocean']

export interface CloudChoice {
  id: string
  connected: boolean
}

// Pure so the CTA states can be tested without the network.
export function cloudChoices(
  providers: readonly NodeProviderResource[],
): CloudChoice[] {
  const byId = new Map(providers.map((p) => [p.provider, p]))
  const ids = [
    ...WANTED,
    ...providers.map((p) => p.provider).filter((p) => !WANTED.includes(p)),
  ]
  return ids.flatMap((id) => {
    const p = byId.get(id)
    if (!p) return []
    return [{ id, connected: p.connected === true || p.status === 'connected' }]
  })
}
