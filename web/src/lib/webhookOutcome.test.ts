import { describe, expect, it } from 'vitest'
import type { WebhookDelivery } from '../types/webhookDelivery'
import { deliveryOutcome, providerWebhooksUrl } from './webhookOutcome'

function withNote(note: string, extra: Partial<WebhookDelivery> = {}) {
  return {
    signature_valid: true,
    status_code: 200,
    note,
    ...extra,
  } as WebhookDelivery
}

describe('deliveryOutcome', () => {
  it('names both branches when the push was to another branch', () => {
    expect(
      deliveryOutcome(
        withNote(
          'ignored: push to "refs/heads/dev", deploys trigger on "refs/heads/main" only',
        ),
      ),
    ).toEqual({
      state: 'skipped',
      reason: 'branch',
      values: { ref: 'dev', target: 'main' },
    })
  })

  it('reads path filter, started and failed deliveries', () => {
    expect(
      deliveryOutcome(
        withNote('skipped: every changed path matched paths_ignore'),
      ).reason,
    ).toBe('pathFilter')
    expect(
      deliveryOutcome(
        withNote('deploy triggered: web:sha1', { attempt_id: 'a1' }),
      ).state,
    ).toBe('started')
    expect(deliveryOutcome(withNote('', { status_code: 401 })).state).toBe(
      'other',
    )
  })
})

describe('providerWebhooksUrl', () => {
  it('points at the provider settings page when it is known', () => {
    expect(providerWebhooksUrl('git@github.com:o/r.git')).toBe(
      'https://github.com/o/r/settings/hooks',
    )
    expect(providerWebhooksUrl('https://git.example.com/o/r', 'gitlab')).toBe(
      'https://git.example.com/o/r/-/hooks',
    )
    expect(providerWebhooksUrl('https://git.example.com/o/r')).toBeNull()
    expect(
      providerWebhooksUrl('https://git.example.com/o/r', 'bitbucket'),
    ).toBeNull()
  })
})
