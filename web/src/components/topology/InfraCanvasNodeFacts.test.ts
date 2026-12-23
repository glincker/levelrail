import { describe, expect, it } from 'vitest'
import { topologyStatus } from '../../lib/canvasNodeFacts'

const t = (key: string, opts?: { result?: string }) =>
  opts?.result ? `${key}:${opts.result}` : key

describe('topologyStatus', () => {
  it('colours ingress by the worst certificate state', () => {
    expect(topologyStatus('ingress', { state: 'healthy' }, t)?.tone).toBe(
      'success',
    )
    expect(topologyStatus('ingress', { state: 'expired' }, t)?.tone).toBe(
      'danger',
    )
    expect(
      topologyStatus('ingress', { state: 'no_certificate' }, t)?.tone,
    ).toBe('warning')
  })

  it('reads the last run of cron and pipeline nodes', () => {
    expect(topologyStatus('cron', { last_result: 'success' }, t)?.tone).toBe(
      'success',
    )
    expect(topologyStatus('pipeline', { last_result: 'failed' }, t)?.tone).toBe(
      'danger',
    )
    expect(topologyStatus('cron', {}, t)).toBeNull()
  })
})
