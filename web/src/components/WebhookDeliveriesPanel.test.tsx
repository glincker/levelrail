import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { webhookDeliveryKeys } from '../queries/webhookDeliveries'
import { gitSourceKeys } from '../queries/gitSources'
import type { AppDetail } from '../types/appDetail'
import type { WebhookDelivery } from '../types/webhookDelivery'
import { deliveryHeadSha } from '../lib/webhookOutcome'
import { WebhookDeliveriesPanel } from './WebhookDeliveriesPanel'

function delivery(id: string, signatureValid: boolean): WebhookDelivery {
  return {
    id,
    service_name: 'web',
    provider: 'github',
    event_type: 'push',
    signature_valid: signatureValid,
    matched: true,
    status_code: signatureValid ? 200 : 401,
    payload: '{}',
    payload_truncated: false,
    received_at: '2026-12-24T00:00:00Z',
  }
}

function page(rows: WebhookDelivery[]) {
  return { pages: [rows], pageParams: [''] }
}

it('says why a push did not deploy and links to the provider hooks', () => {
  const client = createTestQueryClient()
  client.setQueryDefaults(webhookDeliveryKeys.list('web'), {
    staleTime: Infinity,
  })
  client.setQueryDefaults(gitSourceKeys.detail('web'), { staleTime: Infinity })
  client.setQueryData(gitSourceKeys.detail('web'), {
    repo_url: 'https://github.com/o/r.git',
  })
  client.setQueryData(
    webhookDeliveryKeys.list('web'),
    page([
      {
        ...delivery('whd_dev', true),
        note: 'ignored: push to "refs/heads/dev", deploys trigger on "refs/heads/main" only',
      },
    ]),
  )
  render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <WebhookDeliveriesPanel app={{ name: 'web' } as AppDetail} />
      </QueryClientProvider>
    </AllI18n>,
  )

  expect(screen.getByText('Not deployed')).toBeTruthy()
  expect(
    screen.getByText('Push was to dev, this app deploys main only.'),
  ).toBeTruthy()
  expect(
    screen
      .getByRole('link', { name: /webhook settings/i })
      .getAttribute('href'),
  ).toBe('https://github.com/o/r/settings/hooks')
})

it('enables Replay only for verified deliveries', () => {
  const client = createTestQueryClient()
  client.setQueryDefaults(webhookDeliveryKeys.list('web'), {
    staleTime: Infinity,
  })
  client.setQueryData(
    webhookDeliveryKeys.list('web'),
    page([delivery('whd_ok', true), delivery('whd_bad', false)]),
  )
  render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <WebhookDeliveriesPanel app={{ name: 'web' } as AppDetail} />
      </QueryClientProvider>
    </AllI18n>,
  )

  const buttons = screen.getAllByRole<HTMLButtonElement>('button', {
    name: 'Replay',
  })
  expect(buttons.map((b) => b.disabled)).toEqual([false, true])
  expect(screen.getByText(/signature did not match/i)).toBeTruthy()
})

it('marks each delivery in the strip, oldest first, in words', () => {
  const client = createTestQueryClient()
  client.setQueryDefaults(webhookDeliveryKeys.list('web'), {
    staleTime: Infinity,
  })
  client.setQueryData(
    webhookDeliveryKeys.list('web'),
    page([
      { ...delivery('whd_new', false), received_at: '2026-12-25T00:00:00Z' },
      delivery('whd_old', true),
    ]),
  )
  render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <WebhookDeliveriesPanel app={{ name: 'web' } as AppDetail} />
      </QueryClientProvider>
    </AllI18n>,
  )

  const strip = screen.getByRole('list', {
    name: 'Recent results, oldest to newest',
  })
  const marks = [...strip.children].map((c) => c.textContent)
  expect(marks[0]).toMatch(/^Succeeded/)
  expect(marks[1]).toMatch(/^Failed/)
})

it('asks for older deliveries with the before cursor', async () => {
  const rows = Array.from({ length: 50 }, (_, i) => delivery(`whd_${i}`, true))
  const fetch = vi.fn((url: string) =>
    Promise.resolve(
      url.includes('/webhook-deliveries')
        ? new Response(JSON.stringify(url.includes('before=') ? [] : rows))
        : new Response('{}', { status: 404 }),
    ),
  )
  vi.stubGlobal('fetch', fetch)
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <WebhookDeliveriesPanel app={{ name: 'web' } as AppDetail} />
      </QueryClientProvider>
    </AllI18n>,
  )

  await userEvent.click(
    await screen.findByRole('button', { name: 'Load older' }),
  )
  expect(fetch.mock.calls.map((c) => c[0])).toContain(
    '/api/v1/apps/web/webhook-deliveries?before=2026-12-24T00%3A00%3A00Z',
  )
  vi.unstubAllGlobals()
})

it('reads the head commit only from a whole payload with a full sha', () => {
  const sha = 'a'.repeat(40)
  const base = delivery('whd', true)
  const payload = JSON.stringify({ after: sha })
  expect(deliveryHeadSha({ ...base, payload })).toBe(sha)
  expect(deliveryHeadSha({ ...base, payload: '{"after":"main"}' })).toBeNull()
  expect(deliveryHeadSha({ ...base, payload: '{"after"' })).toBeNull()
  expect(
    deliveryHeadSha({ ...base, payload: `{"after":"${'0'.repeat(40)}"}` }),
  ).toBeNull()
})
