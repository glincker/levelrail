import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  parseInviteList,
  recheckInvite,
  runInvites,
  splitKnown,
  type InviteRow,
} from './inviteList'

afterEach(() => {
  vi.unstubAllGlobals()
})

const answer = (status: number, body: unknown) =>
  Promise.resolve({
    ok: status < 300,
    status,
    headers: new Headers(),
    json: () => Promise.resolve(body),
  } as unknown as Response)

/** Answers each POST by address; GET returns the pending list. */
function stubInvites(
  post: Record<string, number | 'offline'>,
  pending: string[] = [],
  members: string[] = [],
) {
  const sent: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method !== 'POST') {
        const emails = url.endsWith('/users') ? members : pending
        return answer(
          200,
          emails.map((email) => ({ email, expired: false })),
        )
      }
      const { email } = JSON.parse(init.body as string) as { email: string }
      sent.push(email)
      const status = post[email] ?? 201
      if (status === 'offline') return Promise.reject(new TypeError('offline'))
      return answer(
        status,
        status === 201
          ? { id: email, email, link: `/accept-invite#token=${email}` }
          : { error: `refused ${status}` },
      )
    }),
  )
  return sent
}

async function run(emails: string[]) {
  const rows = new Map<string, InviteRow>()
  await runInvites(
    emails,
    'viewer',
    (row) => rows.set(row.email, row),
    () => false,
  )
  return emails.map((e) => rows.get(e)?.state)
}

describe('parseInviteList', () => {
  it('splits, drops duplicates without regard to case and names bad lines', () => {
    expect(parseInviteList('a@x.io, A@X.io\nnope;b@x.io')).toEqual({
      addresses: ['a@x.io', 'b@x.io'],
      rejected: [{ line: 2, text: 'nope' }],
      duplicates: ['A@X.io'],
    })
  })

  it('rejects zero width characters instead of shortening the address', () => {
    for (const code of [0xfeff, 0x200b, 0x200d, 0x2060]) {
      const text = `a@x.io${String.fromCharCode(code)}m`
      expect(parseInviteList(text)).toEqual({
        addresses: [],
        rejected: [{ line: 1, text }],
        duplicates: [],
      })
    }
  })

  it('sets aside members and waiting invites, but not expired ones', () => {
    const invites = [
      { email: 'B@x.io', expired: false },
      { email: 'c@x.io', expired: true },
    ] as Parameters<typeof splitKnown>[2]
    expect(
      splitKnown(['a@x.io', 'b@x.io', 'c@x.io'], ['A@x.io'], invites),
    ).toEqual({ send: ['c@x.io'], members: ['a@x.io'], invited: ['b@x.io'] })
  })
})

describe('runInvites', () => {
  it('keeps going past a 409 and marks no answer as unclear', async () => {
    const sent = stubInvites({ 'b@x.io': 409, 'c@x.io': 'offline' })
    expect(await run(['a@x.io', 'b@x.io', 'c@x.io', 'd@x.io'])).toEqual([
      'invited',
      'alreadyInvited',
      'unclear',
      'invited',
    ])
    expect(sent).toHaveLength(4)
  })

  it('stops at a 403', async () => {
    const sent = stubInvites({ 'a@x.io': 403 })
    expect(await run(['a@x.io', 'b@x.io'])).toEqual(['refused', 'notSent'])
    expect(sent).toEqual(['a@x.io'])
  })
})

describe('recheckInvite', () => {
  it('does not resend when an invite is already waiting', async () => {
    const sent = stubInvites({}, ['A@x.io'])
    expect((await recheckInvite('a@x.io', 'viewer')).state).toBe('linkLost')
    expect(sent).toEqual([])
  })

  it('reports a member instead of resending', async () => {
    const sent = stubInvites({}, [], ['A@x.io'])
    expect((await recheckInvite('a@x.io', 'viewer')).state).toBe('member')
    expect(sent).toEqual([])
  })

  it('sends again when the list shows none', async () => {
    const sent = stubInvites({})
    expect((await recheckInvite('a@x.io', 'viewer')).state).toBe('invited')
    expect(sent).toEqual(['a@x.io'])
  })
})
