import { webcrypto } from 'node:crypto'
import { describe, expect, it } from 'vitest'
import { createDraftStore, type DraftDeps } from './credentialDraft'

class Mem implements Storage {
  private m = new Map<string, string>()
  get length() {
    return this.m.size
  }
  clear() {
    this.m.clear()
  }
  getItem(k: string) {
    return this.m.get(k) ?? null
  }
  key(i: number) {
    return [...this.m.keys()][i] ?? null
  }
  removeItem(k: string) {
    this.m.delete(k)
  }
  setItem(k: string, v: string) {
    this.m.set(k, v)
  }
  [name: string]: unknown
}

function rig() {
  const local = new Mem()
  const session = new Mem()
  let key: CryptoKey | null = null
  const t = { now: 1_000_000, user: 'dana' as string | null }
  const deps: DraftDeps = {
    local,
    session,
    subtle: webcrypto.subtle as unknown as SubtleCrypto,
    keys: {
      get: () => Promise.resolve(key),
      put: (k) => {
        key = k
        return Promise.resolve()
      },
    },
    now: () => t.now,
    user: () => t.user,
  }
  return { store: createDraftStore(deps), local, session, t }
}

const SENSITIVE = new Set(['secret', 'role_arn'])
const VALUES = { id: 'LTAIfake', secret: 'fake-secret', role_arn: 'arn:fake' }

describe('credential drafts', () => {
  it('round trips an encrypted timed draft and never stores plaintext', async () => {
    const { store, local } = rig()
    await store.save('alibaba', 'ram-user', 5, VALUES, SENSITIVE)
    const raw = local.getItem('levelrail.credDraft.v1.alibaba') ?? ''
    expect(raw).not.toContain('fake-secret')
    expect(raw).not.toContain('LTAIfake')
    const r = await store.load('alibaba', 'ram-user')
    expect(r?.values).toEqual(VALUES)
  })

  it('deletes and ignores an expired draft', async () => {
    const { store, local, t } = rig()
    await store.save('alibaba', 'ram-user', 5, VALUES, SENSITIVE)
    t.now += 5 * 60_000 + 1
    expect(await store.load('alibaba', 'ram-user')).toBeNull()
    expect(local.getItem('levelrail.credDraft.v1.alibaba')).toBeNull()
  })

  it('keeps no secret on the tab only choice', async () => {
    const { store, session } = rig()
    await store.save('alibaba', 'ram-user', 'tab', VALUES, SENSITIVE)
    const raw = session.getItem('levelrail.credDraft.v1.alibaba') ?? ''
    expect(raw).not.toContain('fake-secret')
    expect(raw).not.toContain('arn:fake')
    expect((await store.load('alibaba', 'ram-user'))?.values).toEqual({
      id: 'LTAIfake',
    })
  })

  it('drops a draft saved by another account', async () => {
    const { store, local, t } = rig()
    await store.save('alibaba', 'ram-user', 30, VALUES, SENSITIVE)
    t.user = 'someone-else'
    expect(await store.load('alibaba', 'ram-user')).toBeNull()
    expect(local.getItem('levelrail.credDraft.v1.alibaba')).toBeNull()
  })

  it('wipes on a mode switch, per provider, and on sign out', async () => {
    const { store, local } = rig()
    await store.save('alibaba', 'ram-user', 30, VALUES, SENSITIVE)
    await store.save('scaleway', 'default', 30, VALUES, SENSITIVE)
    expect(await store.load('alibaba', 'sts-role')).toBeNull()
    expect(local.getItem('levelrail.credDraft.v1.alibaba')).toBeNull()
    expect((await store.load('scaleway', 'default'))?.values).toEqual(VALUES)
    store.clearAll()
    expect(await store.load('scaleway', 'default')).toBeNull()
  })

  it('without WebCrypto a timed draft is tab only and keeps no secret', async () => {
    const local = new Mem()
    const session = new Mem()
    const store = createDraftStore({
      local,
      session,
      keys: { get: () => Promise.resolve(null), put: () => Promise.resolve() },
      now: () => 0,
      user: () => 'dana',
    })
    await store.save('alibaba', 'ram-user', 30, VALUES, SENSITIVE)
    expect(local.length).toBe(0)
    expect((await store.load('alibaba', 'ram-user'))?.values).toEqual({
      id: 'LTAIfake',
    })
  })

  it('Off wipes every stored draft immediately', async () => {
    const { store } = rig()
    store.setChoice(30)
    await store.save('alibaba', 'ram-user', 30, VALUES, SENSITIVE)
    store.setChoice('off')
    expect(store.getChoice()).toBe('off')
    expect(await store.load('alibaba', 'ram-user')).toBeNull()
  })
})
