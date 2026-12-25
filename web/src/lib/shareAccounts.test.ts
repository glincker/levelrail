import { afterEach, describe, expect, it, vi } from 'vitest'
import type { NetworkShare } from '../types/networkShare'
import { changeSharePasswords, sameUser, shareAccounts } from './shareAccounts'

const share = (id: string, over: Partial<NetworkShare> = {}): NetworkShare => ({
  id,
  name: id,
  protocol: 'cifs',
  host: 'nas.local',
  remote_path: `/${id}`,
  username: 'svc',
  mount_options: 'uid=1000',
  created_at: '2026-01-01T00:00:00Z',
  ...over,
})

const PASSWORD = 'n3w-pass'

function fakeFetch(
  list: NetworkShare[],
  { put = 200, test = 200 }: { put?: number; test?: number } = {},
) {
  const calls: { method: string; url: string; body?: string }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      calls.push({ method, url, body: init?.body as string | undefined })
      if (method === 'GET') return Promise.resolve(Response.json(list))
      const status = method === 'PUT' ? put : test
      if (status === 204) {
        return Promise.resolve(new Response(null, { status }))
      }
      return Promise.resolve(
        Response.json(
          status === 200 ? { mounted: true } : { error: 'server says no' },
          { status },
        ),
      )
    }),
  )
  return calls
}

const run = (shares: NetworkShare[]) =>
  changeSharePasswords(shares, PASSWORD, {
    verify: true,
    onResult: () => {},
    alive: () => true,
  })

afterEach(() => vi.unstubAllGlobals())

describe('shareAccounts', () => {
  it('groups CIFS shares by host without case and by user', () => {
    const accounts = shareAccounts([
      share('a'),
      share('b', { host: 'NAS.local' }),
      share('c', { username: 'other' }),
      share('d', { protocol: 'nfs' }),
    ])
    expect(accounts.map((a) => a.shares.map((s) => s.id))).toEqual([
      ['a', 'b'],
      ['c'],
    ])
  })

  it.each([
    'ip=10.0.0.9',
    'uid=1000, ADDR = 10.0.0.9',
    'port=4450',
    'sec=ntlmssp',
    'unc=//other/x',
    'source=//other/x',
    'domain=CORP',
    'dom=CORP',
    'workgroup=CORP',
    'username=admin',
  ])('keeps a share mounted with %s in its own account', (mount_options) => {
    const accounts = shareAccounts([
      share('a'),
      share('b', { mount_options: 'uid=0,vers=3.1.1' }),
      share('c', { mount_options }),
    ])
    expect(accounts.map((a) => a.shares.map((s) => s.id))).toEqual([
      ['a', 'b'],
      ['c'],
    ])
  })

  it('reads the option name without case or spaces', () => {
    const accounts = shareAccounts([
      share('a', { mount_options: 'ip=10.0.0.9' }),
      share('b', { mount_options: 'uid=1000, IP = 10.0.0.9' }),
    ])
    expect(accounts.map((a) => a.options)).toEqual(['ip=10.0.0.9'])
  })

  it('tells users apart by domain but not by server option', () => {
    const plain = share('a')
    expect(sameUser(plain, share('b', { mount_options: 'ip=10.0.0.9' }))).toBe(
      true,
    )
    expect(sameUser(plain, share('b', { mount_options: 'domain=X' }))).toBe(
      false,
    )
  })
})

describe('changeSharePasswords', () => {
  const three = [share('a'), share('b'), share('c')]

  it('keeps every field and tests only the first share', async () => {
    const calls = fakeFetch(three)
    const end = await run(three)
    expect(end.stop).toBeUndefined()
    const puts = calls.filter((c) => c.method === 'PUT')
    expect(puts).toHaveLength(3)
    expect(JSON.parse(puts[0]?.body ?? '')).toEqual({
      name: 'a',
      protocol: 'cifs',
      host: 'nas.local',
      remote_path: '/a',
      mount_options: 'uid=1000',
      username: 'svc',
      password: PASSWORD,
    })
    expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1)
    expect(calls.every((c) => !c.url.includes(PASSWORD))).toBe(true)
  })

  it.each([
    [502, 'test_failed'],
    [204, 'port_only'],
    [429, 'rate_limited'],
  ])('stops after the first share on a %s test', async (test, stop) => {
    const calls = fakeFetch(three, { test })
    const end = await run(three)
    expect(end.stop).toBe(stop)
    expect(end.remaining).toHaveLength(2)
    expect(calls.filter((c) => c.method === 'PUT')).toHaveLength(1)
  })

  it.each([
    [401, 'signed_out'],
    [403, 'denied'],
    [501, 'not_configured'],
    [500, 'save_failed'],
  ])('sends one save only when it answers %s', async (put, stop) => {
    const calls = fakeFetch(three, { put })
    expect((await run(three)).stop).toBe(stop)
    expect(calls.filter((c) => c.method === 'PUT')).toHaveLength(1)
  })

  it('skips a share edited meanwhile and tests the next one', async () => {
    const calls = fakeFetch([
      share('a', { remote_path: '/moved' }),
      ...three.slice(1),
    ])
    const end = await run(three)
    expect(end.tested).toBe('b')
    expect(calls.filter((c) => c.method === 'PUT')).toHaveLength(2)
  })
})
