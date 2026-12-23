import { describe, expect, it } from 'vitest'
import {
  APP_STATUS_WORDS,
  appStatusWord,
  summarizeAppStatus,
} from './appStatus'
import settingsKit from '../locales/en/settingsKit.json'
import type { ReconcileCondition } from '../types/deploy'

function condition(overrides: Partial<ReconcileCondition>): ReconcileCondition {
  return {
    Type: 'Ready',
    Status: 'True',
    Reason: 'AlreadyRunning',
    Message: '',
    LastTransitionTime: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

describe('summarizeAppStatus', () => {
  it('reports no status yet for an empty conditions list', () => {
    expect(summarizeAppStatus([])).toEqual({
      label: 'No status yet',
      variant: 'muted',
    })
  })

  it('reports healthy when every condition is true', () => {
    expect(summarizeAppStatus([condition({})])).toEqual({
      label: 'Healthy',
      variant: 'success',
    })
  })

  it('reports attention needed for any false condition regardless of others', () => {
    const result = summarizeAppStatus([
      condition({}),
      condition({ Type: 'EgressPolicyReady', Status: 'False' }),
    ])
    expect(result).toEqual({
      label: 'Attention needed',
      variant: 'destructive',
    })
  })

  // The exact regression found via real deployment testing: an app with
  // no egress policy configured (the common case for virtually every
  // app) carries a permanently-Unknown EgressPolicyReady condition that
  // must not keep an otherwise-healthy app stuck on "Reconciling".
  it('reports healthy when the only non-true condition is an unconfigured optional feature', () => {
    const result = summarizeAppStatus([
      condition({}),
      condition({
        Type: 'EgressPolicyReady',
        Status: 'Unknown',
        Reason: 'NotConfigured',
      }),
    ])
    expect(result).toEqual({ label: 'Healthy', variant: 'success' })
  })

  it('reports healthy when the only non-true condition is a disabled optional integration', () => {
    const result = summarizeAppStatus([
      condition({}),
      condition({ Type: 'Ready', Status: 'Unknown', Reason: 'Disabled' }),
    ])
    expect(result).toEqual({ label: 'Healthy', variant: 'success' })
  })

  it('reports healthy when a side check could not run on the node', () => {
    const result = summarizeAppStatus([
      condition({}),
      condition({
        Type: 'VolumesWritable',
        Status: 'Unknown',
        Reason: 'Unverified',
      }),
    ])
    expect(result).toEqual({ label: 'Healthy', variant: 'success' })
  })

  it('reports not deployed for an app awaiting its first build', () => {
    const result = summarizeAppStatus([
      condition({ Status: 'Unknown', Reason: 'AwaitingFirstBuild' }),
    ])
    expect(result).toEqual({ label: 'Not deployed', variant: 'muted' })
  })

  it('still reports reconciling for a genuinely pending unknown condition', () => {
    const result = summarizeAppStatus([
      condition({ Status: 'Unknown', Reason: 'PullingImage' }),
    ])
    expect(result).toEqual({ label: 'Reconciling', variant: 'muted' })
  })

  it('reports stopped when any condition reports Suspended, overriding everything else', () => {
    const result = summarizeAppStatus([
      condition({ Reason: 'Suspended' }),
      condition({ Type: 'EgressPolicyReady', Status: 'False' }),
    ])
    expect(result).toEqual({ label: 'Stopped', variant: 'muted' })
  })
})

describe('app status vocabulary', () => {
  it('maps the summary rollup onto the shared words', () => {
    expect(appStatusWord('Attention needed')).toBe('degraded')
    expect(appStatusWord('Healthy')).toBe('healthy')
    expect(appStatusWord('Node offline')).toBe('nodeOffline')
    expect(appStatusWord('Healthy', true)).toBe('deploying')
  })

  it('gives every word an English label', () => {
    const states: Record<string, string> = settingsKit.healthPage.state
    for (const { labelKey } of Object.values(APP_STATUS_WORDS)) {
      expect(states[labelKey.split('.').pop() ?? '']).toBeTruthy()
    }
  })
})
