import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { EmailDeliveryLog } from './EmailDeliveryLog'

afterEach(() => vi.unstubAllGlobals())

describe('EmailDeliveryLog', () => {
  it('asks only for failed deliveries when opened from the failed count', async () => {
    const fetchMock = vi.fn<(url: string) => Promise<Response>>(() =>
      Promise.resolve(new Response(JSON.stringify({ deliveries: [] }))),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <EmailDeliveryLog initialStatus="failed" />
        </QueryClientProvider>
      </AllI18n>,
    )
    await waitFor(() => {
      expect(fetchMock.mock.calls[0]?.[0]).toContain('status=failed')
    })
  })
})
