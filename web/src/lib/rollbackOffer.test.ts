import { describe, expect, it } from 'vitest'
import type { DeployAttempt } from '../types/deployAttempt'
import { rollbackOffer, ROLLBACK_OFFER_WINDOW_MS } from './rollbackOffer'

const NOW = Date.parse('2026-12-20T12:00:00Z')
const MIN = 60_000
const awake = { stopped: false, sleeping: false }

function attempt(
  id: string,
  status: DeployAttempt['status'],
  minutesAgo: number,
): DeployAttempt {
  return {
    id,
    service_name: 'api',
    image: `registry/api:${id}`,
    status,
    started_at: new Date(NOW - (minutesAgo + 1) * MIN).toISOString(),
    finished_at: new Date(NOW - minutesAgo * MIN).toISOString(),
  }
}

const good = [attempt('d2', 'succeeded', 5), attempt('d1', 'succeeded', 600)]

describe('rollbackOffer', () => {
  it('offers the previous good deploy when red soon after a deploy', () => {
    const offer = rollbackOffer(awake, good, 'failing', NOW)
    expect(offer).toMatchObject({
      deployId: 'd1',
      currentId: 'd2',
      label: 'api:d1',
    })
  })

  it('stays quiet when healthy', () => {
    expect(rollbackOffer(awake, good, 'healthy', NOW)).toBeNull()
    expect(rollbackOffer(awake, good, undefined, NOW)).toBeNull()
  })

  it('stays quiet while a deploy is in progress', () => {
    const deploys = [attempt('d3', 'running', 0), ...good]
    expect(rollbackOffer(awake, deploys, 'failing', NOW)).toBeNull()
  })

  it('stays quiet when the latest deploy is older than the window', () => {
    const old = [attempt('d2', 'succeeded', 31), good[1]!]
    expect(rollbackOffer(awake, old, 'failing', NOW)).toBeNull()
    expect(ROLLBACK_OFFER_WINDOW_MS).toBe(30 * MIN)
  })

  it('stays quiet without a previous good deploy', () => {
    const only = [good[0]!, attempt('d0', 'failed', 700)]
    expect(rollbackOffer(awake, only, 'failing', NOW)).toBeNull()
  })

  it('stays quiet when the app is stopped or asleep', () => {
    expect(
      rollbackOffer({ stopped: true, sleeping: false }, good, 'failing', NOW),
    ).toBeNull()
    expect(
      rollbackOffer({ stopped: false, sleeping: true }, good, 'failing', NOW),
    ).toBeNull()
  })

  it('stays quiet when the latest deploy failed', () => {
    const failed = [attempt('d3', 'failed', 2), ...good]
    expect(rollbackOffer(awake, failed, 'failing', NOW)).toBeNull()
  })
})
