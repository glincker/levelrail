import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { webhookDeliveryKeys } from '../queries/webhookDeliveries'
import type { AppDetail } from '../types/appDetail'
import type { WebhookDelivery } from '../types/webhookDelivery'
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

it('enables Replay only for verified deliveries', () => {
  const client = createTestQueryClient()
  client.setQueryDefaults(webhookDeliveryKeys.list('web'), {
    staleTime: Infinity,
  })
  client.setQueryData(webhookDeliveryKeys.list('web'), [
    delivery('whd_ok', true),
    delivery('whd_bad', false),
  ])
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
})
