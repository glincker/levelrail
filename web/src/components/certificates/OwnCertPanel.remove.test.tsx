import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { jsonResponse, stubFetch } from '../../test/proxyTestUtils'
import { OwnCertPanel } from './OwnCertPanel'

describe('OwnCertPanel remove', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('names the hosts served before a certificate is removed', async () => {
    const user = userEvent.setup()
    stubFetch({
      'GET /api/v1/tls/library': () =>
        jsonResponse({
          items: [
            {
              id: 'c1',
              name: 'Lab wildcard',
              sans: ['*.lab.test'],
              served_hosts: ['app.lab.test'],
              not_before: '2026-01-01T00:00:00Z',
              not_after: '2036-01-01T00:00:00Z',
              days_left: 900,
              expired: false,
              active_version: 1,
            },
          ],
        }),
    })
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <AllI18n>
          <OwnCertPanel health={null} onHealth={vi.fn()} onUpload={vi.fn()} />
        </AllI18n>
      </QueryClientProvider>,
    )
    await user.click(
      await screen.findByRole('button', {
        name: 'More actions for Lab wildcard',
      }),
    )
    await user.click(await screen.findByRole('menuitem', { name: 'Remove' }))
    expect(
      await screen.findByText(/Served now: app\.lab\.test\./),
    ).toBeInTheDocument()
  })
})
