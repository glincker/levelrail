import { describe, expect, it, vi } from 'vitest'
import { createScenarioFetch } from './interceptor'
import { buildScenario } from './fixtures/scenarios'
import { parseProviderCatalog } from '../lib/nodeProviders/catalog'

function rich() {
  const onMutation = vi.fn()
  const fetchLike = createScenarioFetch({
    scenario: 'rich',
    data: buildScenario('rich'),
    base: vi.fn(),
    onMutation,
  })
  return { fetchLike, onMutation }
}

describe('provider catalog fixtures', () => {
  it('serves builtin, installable, installed and mismatched providers', async () => {
    const { fetchLike } = rich()
    const catalog = parseProviderCatalog(
      await (await fetchLike('/api/v1/node-providers')).json(),
    )
    const byId = new Map(catalog.map((e) => [e.id, e]))
    expect(byId.get('hetzner')?.source).toBe('builtin')
    expect(byId.get('scaleway')).toMatchObject({
      installed: false,
      sizeBytes: 14_000_000,
      license: 'Apache-2.0',
      egressHosts: ['api.scaleway.com'],
    })
    expect(byId.get('scaleway')?.credentialFields).toHaveLength(3)
    expect(byId.get('fake-cloud')?.installed).toBe(true)
    expect(byId.get('alibaba-cloud')?.contractOk).toBe(false)
  })

  it('walks an install job through every status without a demo toast', async () => {
    const { fetchLike, onMutation } = rich()
    const start = await fetchLike('/api/v1/plugins/install-jobs', {
      method: 'POST',
      body: JSON.stringify({ id: 'scaleway' }),
    })
    const { job_id } = (await start.json()) as { job_id: string }
    const seen: string[] = []
    for (let i = 0; i < 5; i += 1) {
      const res = await fetchLike(`/api/v1/plugins/install-jobs/${job_id}`)
      seen.push(((await res.json()) as { status: string }).status)
    }
    expect(seen).toEqual([
      'downloading',
      'verifying',
      'starting',
      'health',
      'ready',
    ])
    expect(onMutation).not.toHaveBeenCalled()
  })

  it('fails the first Tencent Cloud attempt so Retry can be tried', async () => {
    const { fetchLike } = rich()
    const run = async () => {
      const start = await fetchLike('/api/v1/plugins/install-jobs', {
        method: 'POST',
        body: JSON.stringify({ id: 'tencent-cloud' }),
      })
      const { job_id } = (await start.json()) as { job_id: string }
      let last = ''
      for (let i = 0; i < 5; i += 1)
        last = (
          (await (
            await fetchLike(`/api/v1/plugins/install-jobs/${job_id}`)
          ).json()) as { status: string }
        ).status
      return last
    }
    expect(await run()).toBe('failed')
    expect(await run()).toBe('ready')
  })
})
