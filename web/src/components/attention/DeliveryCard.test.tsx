import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { attentionDeliveryKeys } from '@/queries/attentionDelivery'
import { DeliveryCard } from './DeliveryCard'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
      <a href={to}>{children}</a>
    ),
  }
})

it('says when no chosen channel receives warnings', () => {
  const client = new QueryClient()
  client.setQueryData(attentionDeliveryKeys.delivery, {
    enabled: true,
    min_severity: 'warning',
    channel_ids: [],
    push: false,
    hold_minutes: 1,
    hourly_cap: 1,
    unrouted_channel_ids: ['chn_1'],
  })
  render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <DeliveryCard />
      </QueryClientProvider>
    </AllI18n>,
  )
  expect(screen.getByRole('status')).toHaveTextContent(
    'No chosen channel can receive server warnings',
  )
})
