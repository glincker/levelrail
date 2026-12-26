import { afterEach, describe, expect, it, vi } from 'vitest'
import { attentionCounts, fetchTrafficSummary } from './trafficSummary'

// Shape of trafficSummaryResource in internal/api/traffic_summary.go.
const API_BODY = {
  generated_at: '2026-01-01T00:00:00Z',
  domains: {
    total: 5,
    live: 2,
    waiting: 0,
    propagating: 0,
    needs_attention: 3,
    not_set_up: 0,
    paused: 0,
    unknown: 0,
  },
  certificates: {
    window_days: 30,
    expiring: 0,
    expired: 0,
    renewal_failing: 0,
  },
  domains_not_resolving: 0,
  attention: 3,
  unavailable: ['zones_not_delegated', 'routes_with_errors'],
}

function respond(status: number, body: unknown = {}) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify(body), {
          status,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    ),
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('fetchTrafficSummary', () => {
  it.each([404, 405, 501])('resolves null quietly on %i', async (status) => {
    respond(status)
    await expect(fetchTrafficSummary()).resolves.toBeNull()
  })

  it('returns the summary on success', async () => {
    respond(200, API_BODY)
    await expect(fetchTrafficSummary()).resolves.toEqual(API_BODY)
  })

  it('throws on a real server error', async () => {
    respond(500, { error: 'boom' })
    await expect(fetchTrafficSummary()).rejects.toThrow()
  })
})

describe('attentionCounts', () => {
  it('reads the API response shape', () => {
    expect(attentionCounts(API_BODY)).toEqual({
      domains: 3,
      dns: 0,
      proxy: 0,
    })
  })

  it('reads the DNS and proxy counts once the server sends them', () => {
    expect(
      attentionCounts({ zones_not_delegated: 1, routes_with_errors: 2 }),
    ).toEqual({ domains: 0, dns: 1, proxy: 2 })
  })

  it('treats missing or bad values as zero', () => {
    expect(attentionCounts(null)).toEqual({ domains: 0, dns: 0, proxy: 0 })
    expect(attentionCounts({ attention: -4 })).toEqual({
      domains: 0,
      dns: 0,
      proxy: 0,
    })
  })
})
