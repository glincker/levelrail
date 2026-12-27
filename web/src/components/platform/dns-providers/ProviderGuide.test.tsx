import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, stubFetch } from '../../../test/proxyTestUtils'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { ProviderGuide } from './ProviderGuide'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ProviderGuide', () => {
  it('shows the steps and token page link without opening anything', async () => {
    stubFetch({
      'GET /api/v1/': () =>
        jsonResponse({
          providers: [
            {
              id: 'hetzner',
              steps: ['Open the console.'],
              scopes: [],
              key_page_url: 'https://example.com/keys',
            },
          ],
        }),
    })
    const { container } = renderWithQueryI18n(<ProviderGuide id="hetzner" />)
    expect(
      await screen.findByRole('link', { name: 'Open key page' }),
    ).toBeVisible()
    expect(screen.getByText('Open the console.')).toBeVisible()
    expect(container.querySelector('details')).toBeNull()
  })
})
