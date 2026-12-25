import { describe, expect, it, vi } from 'vitest'
import { createScenarioFetch, resetUnmockedReads } from '../interceptor'
import { buildScenario, type ScenarioName } from './scenarios'
import { areaRead } from './areaReads'
import { NO_FIXTURE } from './noFixture'
import type { SearchResponse } from '../../queries/search'

const PATHS = [
  '/system/restart',
  '/settings/server-profile',
  '/system/janitor',
  '/system/disk/history',
  '/auth/tokens',
  '/roles',
  '/incidents',
  '/backup-targets/field-descriptors',
  '/database-versions?engine=postgres',
  '/firewall/edge/status',
  '/firewall/edge/rules',
  '/costs/explore?group_by=app&granularity=daily&period=mtd',
  '/costs/anomalies?days=7',
  '/pipelines/summary',
  '/sso/settings',
  '/teams/t-1/members',
  '/images?node=local',
  '/fixes',
  '/stacks',
  '/iac/unmanaged',
  '/project-templates',
  '/search?q=restart+api',
]

function fetcher(scenario: ScenarioName) {
  return createScenarioFetch({
    scenario,
    data: buildScenario(scenario),
    base: vi.fn(() => Promise.resolve(new Response('live'))),
    onMutation: vi.fn(),
  })
}

describe('area fixtures', () => {
  it.each(['rich', 'empty', 'viewer'] as const)(
    'answers every registered path in %s with a 200 json body',
    async (scenario) => {
      const f = fetcher(scenario)
      for (const p of PATHS) {
        const res = await f(`/api/v1${p}`)
        expect(res.status, p).toBe(200)
        expect(await res.json(), p).not.toBeUndefined()
      }
    },
  )

  it('reads a sentence search and offers alternatives on a miss', async () => {
    const get = async (q: string) =>
      (await (
        await fetcher('rich')(`/api/v1/search?q=${q}`)
      ).json()) as SearchResponse
    const read = await get('restart+zzz')
    expect(read.interpretation?.verb).toBe('restart')
    expect(read.alternatives?.map((a) => a.type)).toContain('logs')
  })

  it('keeps token rows masked and lists empty when the scenario is empty', async () => {
    const rich = (await (
      await fetcher('rich')('/api/v1/auth/tokens')
    ).json()) as {
      name: string
    }[]
    expect(rich.every((t) => t.name.includes('lr_dev_xxxx'))).toBe(true)
    const empty = (await (
      await fetcher('empty')('/api/v1/auth/tokens')
    ).json()) as unknown[]
    expect(empty).toEqual([])
  })

  it('shapes the paged token list the table reads', async () => {
    const page = (await (
      await fetcher('rich')('/api/v1/auth/tokens?limit=50&sort=created')
    ).json()) as { items: unknown[]; total: number }
    expect(page.items).toHaveLength(page.total)
  })

  it('leaves unknown paths to the unmocked warning', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined)
    resetUnmockedReads()
    const res = await fetcher('rich')('/api/v1/definitely/not/mocked')
    expect(res.status).toBe(404)
    expect(warn).toHaveBeenCalledWith(
      '[scenario] unmocked GET /api/v1/definitely/not/mocked',
    )
    expect(
      areaRead(buildScenario('rich'), new URL('http://x/api/v1/nope')),
    ).toBe(NO_FIXTURE)
    warn.mockRestore()
    resetUnmockedReads()
  })
})
