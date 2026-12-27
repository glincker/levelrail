import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { WebhookDeliveryRow } from './WebhookDeliveryRow'

it('shows the failure and its next step, with the payload one button away', async () => {
  const user = userEvent.setup()
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <WebhookDeliveryRow
          appName="web"
          hooksUrl="https://github.com/o/r/settings/hooks"
          delivery={{
            id: 'whd_bad',
            service_name: 'web',
            provider: 'github',
            event_type: 'push',
            signature_valid: false,
            matched: true,
            status_code: 401,
            payload: '{"ref":"main"}',
            payload_truncated: false,
            error: 'signature mismatch',
            received_at: '2026-12-24T00:00:00Z',
          }}
        />
      </QueryClientProvider>
    </AllI18n>,
  )

  expect(screen.getByText('signature mismatch')).toBeVisible()
  expect(screen.getByRole('link', { name: 'Open it there' })).toBeVisible()

  const toggle = screen.getByRole('button', { name: /payload/i })
  expect(toggle.getAttribute('aria-expanded')).toBe('false')
  await user.click(toggle)
  expect(toggle.getAttribute('aria-expanded')).toBe('true')
})
