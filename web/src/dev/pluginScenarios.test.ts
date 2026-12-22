import { describe, expect, it, vi } from 'vitest'
import { createScenarioFetch } from './interceptor'
import { buildScenario, SCENARIO_NAMES } from './fixtures/scenarios'
import type { ScenarioName } from './fixtures/scenarios'

function api(name: ScenarioName) {
  const fetchLike = createScenarioFetch({
    scenario: name,
    data: buildScenario(name),
    base: vi.fn(),
    onMutation: vi.fn(),
  })
  return async (path: string) => {
    const res = await fetchLike(path)
    return { status: res.status, body: (await res.json()) as unknown }
  }
}

describe('plugin and beta scenarios', () => {
  it('rich enables plugins and lists the plugin kinds', async () => {
    const get = api('rich')
    const dev = (await get('/api/v1/dev-mode')).body as {
      experimental: string[]
    }
    expect(dev.experimental).toContain('plugins')
    expect((await get('/api/v1/settings/beta-features')).status).toBe(200)
    const plugins = (await get('/api/v1/plugins')).body as Array<{
      kind: string
    }>
    expect(plugins.map((p) => p.kind).sort()).toEqual([
      'cloud_provider',
      'dns_provider',
      'notification_channel',
    ])
    expect((await get('/api/v1/plugin-keys')).status).toBe(200)
    expect((await get('/api/v1/plugin-marketplace')).status).toBe(200)
  })

  it('every scenario but viewer signs the user in with root', () => {
    for (const name of SCENARIO_NAMES) {
      const own = buildScenario(name).users.find((u) => u.id === 'u-1')
      expect(own?.abilities.includes('root'), name).toBe(name !== 'viewer')
    }
  })

  it('connected has Scaleway installed, connected and a node', async () => {
    const get = api('connected')
    const rows = (await get('/api/v1/node-providers')).body as Array<
      Record<string, unknown>
    >
    expect(rows.some((r) => r.id === 'scaleway' && r.installed === true)).toBe(
      true,
    )
    expect(rows.some((r) => r.provider === 'scaleway' && r.has_token)).toBe(
      true,
    )
    const regions = (await get('/api/v1/node-providers/scaleway/regions'))
      .body as Array<{ id: string }>
    expect(regions.map((r) => r.id)).toEqual(['fr-par', 'nl-ams', 'pl-waw'])
    const sizes = (
      await get('/api/v1/node-providers/scaleway/sizes?region=fr-par')
    ).body as Array<{ currency: string }>
    expect(sizes.length).toBeGreaterThanOrEqual(4)
    expect(sizes[0]?.currency).toBe('EUR')
    const nodes = (await get('/api/v1/nodes')).body as Array<{
      provider?: string
    }>
    expect(nodes.some((n) => n.provider === 'scaleway')).toBe(true)
  })
})
