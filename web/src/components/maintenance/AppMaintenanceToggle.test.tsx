import { screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { AppMaintenanceToggle } from './AppMaintenanceToggle'

afterEach(() => {
  vi.unstubAllGlobals()
})

it('links to the app domains page when the app has no domain', async () => {
  vi.stubGlobal('fetch', () =>
    Promise.resolve(
      new Response(
        JSON.stringify({
          app: 'shop',
          enabled: false,
          all: false,
          total_domains: 0,
          active_domains: 0,
          domains: [],
        }),
      ),
    ),
  )
  renderWithQueryI18n(<AppMaintenanceToggle appName="shop" />)
  expect(
    await screen.findByRole('link', { name: 'Add a domain' }),
  ).toHaveAttribute('href', '/apps/shop/domains')
})
