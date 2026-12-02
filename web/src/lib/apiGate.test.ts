import { describe, expect, it, vi } from 'vitest'
import {
  API_FIRST_PAINT_BUDGET,
  createApiGate,
  isCriticalApiCall,
} from './apiGate'

const STAMPEDE = [
  '/api/v1/shell',
  '/api/v1/apps-summary',
  '/api/v1/apps?limit=8',
  '/api/v1/apps?status=failing&limit=8',
  '/api/v1/dashboards',
  '/api/v1/setup/guide',
  '/api/v1/me/preferences/appearance',
  '/api/v1/apps',
  '/api/v1/apps?status=failing&limit=100',
  '/api/v1/apps?limit=1',
  '/api/v1/nodes',
  '/api/v1/certificates',
  '/api/v1/updates',
  '/api/v1/updates/auto',
  '/api/v1/attention/feed',
  '/api/v1/inbox?limit=50',
  '/api/v1/inbox/unread-count',
  '/api/v1/auth/sign-in-requests',
  '/api/v1/auth/my-credentials',
  '/api/v1/functions?window=1h',
  '/api/v1/traffic/summary',
  '/api/v1/silences',
  '/api/v1/changelog',
  '/api/v1/docker/health',
  '/api/v1/deploy-approvals?status=pending',
  '/api/v1/addons',
]

describe('apiGate', () => {
  it('keeps first-paint calls under budget and holds the rest until paint', async () => {
    const base = vi.fn(() => Promise.resolve(new Response('{}')))
    const gate = createApiGate({ base, staggerMs: 1 })
    const pending = STAMPEDE.map((u) => gate.fetch(u))
    const sent = base.mock.calls.length
    expect(sent).toBe(STAMPEDE.filter(isCriticalApiCall).length)
    expect(sent).toBeLessThanOrEqual(API_FIRST_PAINT_BUDGET)
    expect(sent).toBeLessThan(STAMPEDE.length / 2)
    gate.firstPaint()
    await Promise.all(pending)
    expect(base).toHaveBeenCalledTimes(STAMPEDE.length)
  })

  it('never holds writes or unengaged pages', async () => {
    const base = vi.fn(() => Promise.resolve(new Response('{}')))
    const gate = createApiGate({ base })
    await gate.fetch('/api/v1/inbox/read', { method: 'POST' })
    expect(base).toHaveBeenCalledTimes(1)
    const off = createApiGate({ base, engaged: false })
    await off.fetch('/api/v1/nodes')
    expect(base).toHaveBeenCalledTimes(2)
  })
})
