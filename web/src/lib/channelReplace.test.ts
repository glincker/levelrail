import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fakeAlerting } from '@/test/fakeAlerting'
import { setStoredUsername } from './authStore'
import { setTeamScope } from './teamScope'
import { replaceChannel, scanChannelUses } from './channelReplace'

beforeEach(() => {
  setStoredUsername('dana')
})

afterEach(() => {
  setTeamScope({ team: '', project: '' })
  vi.unstubAllGlobals()
})

const noProgress = () => undefined

async function run(api: ReturnType<typeof fakeAlerting>, seesAll = true) {
  vi.stubGlobal('fetch', api.fetch)
  const scan = await scanChannelUses('old', seesAll)
  return replaceChannel('old', 'new', scan.uses, noProgress, seesAll)
}

describe('replaceChannel', () => {
  it('moves rules, deploy messages and routes, then deletes', async () => {
    const api = fakeAlerting()
    const out = await run(api)

    expect(out).toMatchObject({ kind: 'moved', channel: { state: 'deleted' } })
    expect(api.state.rules.web?.[0]?.channel_id).toBe('new')
    expect(api.state.targets.web?.map((t) => t.channel_id)).toEqual(['new'])
    expect(api.state.routes[0]?.channel_id).toBe('new')
    expect(api.state.channels).not.toContain('old')
    // Only the ids go back, never the resolved address.
    const put = api.writes.find((w) => w.url.includes('/alerts/r1'))
    expect(put?.body).toEqual({ channel_id: 'new' })
    const post = api.writes.findIndex((w) =>
      w.url.endsWith('/web/deploy-notify-targets'),
    )
    const del = api.writes.findIndex((w) =>
      w.url.endsWith('/deploy-notify-targets/t1'),
    )
    expect(post).toBeGreaterThan(-1)
    expect(del).toBeGreaterThan(post)
  })

  it('moves nothing when the test message fails', async () => {
    const api = fakeAlerting({ fail: { 'POST /new/test': 502 } })
    const out = await run(api)

    expect(out).toMatchObject({ kind: 'test_failed', unclear: false })
    expect(api.writes).toHaveLength(1)
    expect(api.state.channels).toContain('old')
  })

  it('keeps the channel when one rule is refused, and hides addresses', async () => {
    const api = fakeAlerting({ fail: { 'PUT /alerts/r1': 400 } })
    const out = await run(api)

    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.channel).toEqual({ state: 'kept' })
    const failed = out.moves.filter((m) => m.state === 'failed')
    expect(failed).toHaveLength(1)
    expect(failed[0]?.message).toBe('refused (hidden)')
    expect(out.left.uses.map((u) => u.id)).toEqual(['r1'])
    expect(api.state.channels).toContain('old')
  })

  it('keeps the channel when an app cannot be read', async () => {
    const api = fakeAlerting({
      apps: ['web', 'locked'],
      fail: { 'GET /locked/alerts': 403 },
    })
    const out = await run(api)

    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.left.unchecked).toMatchObject([{ what: 'rules', app: 'locked' }])
    expect(out.channel).toEqual({ state: 'kept' })
    expect(api.state.channels).toContain('old')
  })

  it('does not create a deploy target the app already has', async () => {
    const api = fakeAlerting()
    api.state.targets.web?.push({
      id: 't2',
      channel_id: 'new',
      enabled: true,
    })
    const out = await run(api)

    expect(out).toMatchObject({ channel: { state: 'deleted' } })
    expect(api.writes.some((w) => w.url.endsWith('targets'))).toBe(false)
    expect(api.state.targets.web?.map((t) => t.id)).toEqual(['t2'])
  })

  it('creates a target when the existing one for the new channel is disabled', async () => {
    const api = fakeAlerting()
    api.state.targets.web?.push({
      id: 't2',
      channel_id: 'new',
      enabled: false,
    })
    await run(api)

    expect(
      api.state.targets.web?.filter((t) => t.channel_id === 'new' && t.enabled),
    ).toHaveLength(1)
  })

  it('deletes straight away when nothing uses the channel', async () => {
    const api = fakeAlerting({ apps: [] })
    api.state.routes = []
    const out = await run(api)

    expect(out).toMatchObject({ moves: [], channel: { state: 'deleted' } })
  })

  it('reads the state again after an unanswered write', async () => {
    const applied = fakeAlerting({ lose: ['PUT /alerts/r1'] })
    expect(await run(applied)).toMatchObject({
      channel: { state: 'deleted' },
    })

    const lost = fakeAlerting({ drop: ['POST /web/deploy-notify-targets'] })
    const out = await run(lost)
    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.moves.find((m) => m.use.kind === 'deploy')?.state).toBe(
      'unclear',
    )
    expect(lost.state.targets.web?.map((t) => t.id)).toEqual(['t1'])
    expect(out.channel).toEqual({ state: 'kept' })
  })

  it('aborts every request with a signal', async () => {
    const api = fakeAlerting()
    await run(api)

    for (const call of api.fetch.mock.calls) {
      expect(call[1]?.signal).toBeInstanceOf(AbortSignal)
    }
  })

  it('never calls the default admin channel unused or deletes it', async () => {
    const api = fakeAlerting({ apps: [] })
    api.state.routes = []
    vi.stubGlobal('fetch', api.fetch)
    const id = 'chn_default_admin_email'
    const scan = await scanChannelUses(id, true)
    expect(scan.unchecked).toMatchObject([{ what: 'defaults' }])

    const out = await replaceChannel(id, 'new', [], noProgress, true)
    expect(out).toMatchObject({ channel: { state: 'kept' } })
    expect(api.writes.map((w) => w.url)).toEqual([
      '/api/v1/notification-channels/new/test',
    ])
  })

  it('keeps the channel for a caller who may not see everything', async () => {
    const api = fakeAlerting()
    const out = await run(api, false)

    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.left.unchecked).toMatchObject([{ what: 'visibility' }])
    expect(out.channel).toEqual({ state: 'kept' })
    expect(api.state.channels).toContain('old')
  })

  it('refuses a rule whose escalation would equal its channel', async () => {
    const api = fakeAlerting()
    Object.assign(api.state.rules.web?.[0] ?? {}, {
      escalate_channel_id: 'old',
    })
    const out = await run(api)

    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.moves.find((m) => m.use.kind === 'rule')?.state).toBe(
      'needsEscalation',
    )
    expect(api.writes.some((w) => w.url.includes('/alerts/'))).toBe(false)
    expect(out.channel).toEqual({ state: 'kept' })
  })

  it('does not count what someone else already changed as moved', async () => {
    const api = fakeAlerting()
    vi.stubGlobal('fetch', api.fetch)
    const scan = await scanChannelUses('old', true)
    api.state.rules.web = []
    api.state.targets.web = []
    api.state.routes = []
    const out = await replaceChannel('old', 'new', scan.uses, noProgress, true)

    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.moves.map((m) => m.state)).toEqual(['gone', 'gone', 'gone'])
    expect(out.channel).toEqual({ state: 'deleted' })
  })

  it('keeps the channel while a project is selected, even for root', async () => {
    setTeamScope({ team: '', project: 'p1' })
    const api = fakeAlerting()
    const out = await run(api)

    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.left.unchecked).toMatchObject([{ what: 'visibility' }])
    expect(out.channel).toEqual({ state: 'kept' })
    expect(api.state.channels).toContain('old')
  })

  it('keeps the channel when root was taken away before the delete', async () => {
    const api = fakeAlerting()
    api.state.abilities = ['write']
    const out = await run(api)

    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.left.unchecked).toMatchObject([{ what: 'visibility' }])
    expect(out.channel).toEqual({ state: 'kept' })
    expect(api.state.channels).toContain('old')
  })
})
