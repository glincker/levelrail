import { vi } from 'vitest'

interface Rule {
  id: string
  name: string
  channel_id?: string
  escalate_channel_id?: string
  notify_url?: string
}

interface Target {
  id: string
  channel_id: string
  enabled: boolean
}

interface FakeOptions {
  apps?: string[]
  /** "METHOD /url-suffix" answered with this status. */
  fail?: Record<string, number>
  /** Applied, but the answer never arrives. */
  lose?: string[]
  /** Never applied and never answered. */
  drop?: string[]
  /** Sent and still unanswered. */
  hang?: string[]
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })
const empty = () => new Response(null, { status: 204 })

// In-memory notification channel "old", used by one rule, one deploy target and one route.
export function fakeAlerting({
  apps = ['web'],
  fail = {},
  lose = [],
  drop = [],
  hang = [],
}: FakeOptions = {}) {
  const state = {
    abilities: ['root'],
    channels: ['old', 'new'],
    rules: {
      web: [
        {
          id: 'r1',
          name: 'CPU high',
          channel_id: 'old',
          notify_url: 'https://hooks.example/secret',
        },
      ],
    } as Record<string, Rule[]>,
    targets: {
      web: [{ id: 't1', channel_id: 'old', enabled: true }],
    } as Record<string, Target[]>,
    routes: [{ id: 'a1', name: 'Critical', channel_id: 'old' }],
  }
  const writes: { url: string; body: unknown }[] = []

  function answer(method: string, path: string, body: unknown): Response {
    const parts = path.replace('/api/v1/', '').split('/')
    const [root, a = '', sub, b = ''] = parts
    if (root === 'notification-channels') {
      if (sub === 'test') return empty()
      if (method === 'DELETE') {
        state.channels = state.channels.filter((c) => c !== a)
        return empty()
      }
      return json(
        state.channels.map((id) => ({
          id,
          name: id === 'new' ? 'Discord' : 'Old Slack',
          enabled: true,
        })),
      )
    }
    if (root === 'alert-routes') {
      if (method !== 'PUT') return json(state.routes)
      const route = state.routes.find((r) => r.id === a)
      Object.assign(route ?? {}, body)
      return json(route)
    }
    if (root === 'users') {
      return json([{ email: 'dana', abilities: state.abilities }])
    }
    if (!a) return json(apps.map((name) => ({ name })))
    if (sub === 'alerts') {
      if (method !== 'PUT') return json(state.rules[a] ?? [])
      const rule = state.rules[a]?.find((r) => r.id === b)
      Object.assign(rule ?? {}, body)
      return json(rule)
    }
    const targets = state.targets[a] ?? []
    if (method === 'POST') {
      const created = { id: 'created', ...(body as Omit<Target, 'id'>) }
      state.targets[a] = [...targets, created]
      return json(created, 201)
    }
    if (method === 'DELETE') {
      state.targets[a] = targets.filter((t) => t.id !== b)
      return empty()
    }
    return json(targets)
  }

  const fetch = vi.fn((url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    const path = url.split('?')[0] ?? url
    const body: unknown = init?.body
      ? JSON.parse(init.body as string)
      : undefined
    const hit = (key: string) => {
      const [m, suffix = ''] = key.split(' ')
      return m === method && path.endsWith(suffix)
    }
    if (method !== 'GET') writes.push({ url: path, body })
    const failed = Object.entries(fail).find(([key]) => hit(key))
    if (failed) {
      return Promise.resolve(
        json({ error: 'refused https://hooks.example/secret' }, failed[1]),
      )
    }
    if (drop.some(hit)) return Promise.reject(new TypeError('timed out'))
    if (hang.some(hit)) return new Promise<Response>(() => undefined)
    const res = answer(method, path, body)
    if (lose.some(hit)) return Promise.reject(new TypeError('timed out'))
    return Promise.resolve(res)
  })

  return { fetch, state, writes }
}
