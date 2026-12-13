import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { EndpointsCatalogPanel } from './EndpointsCatalogPanel'

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('EndpointsCatalogPanel', () => {
  it('lists endpoints with copy buttons', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json({
            endpoints: [
              {
                name: 'health',
                method: 'GET',
                path: '/healthz',
                url: 'https://lr.test/healthz',
                auth: 'none',
                use: 'process is up',
              },
            ],
          }),
        ),
      ),
    )
    renderWithQueryI18n(<EndpointsCatalogPanel />)
    expect(await screen.findByText('https://lr.test/healthz')).toBeVisible()
    expect(
      screen.getByRole('button', { name: 'Copy URL for health' }),
    ).toBeInTheDocument()
  })

  it('shows empty and error states', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ endpoints: [] }))),
    )
    const first = renderWithQueryI18n(<EndpointsCatalogPanel />)
    expect(await screen.findByText(/No endpoints/)).toBeInTheDocument()
    first.unmount()
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ error: 'x' }, 500))),
    )
    renderWithQueryI18n(<EndpointsCatalogPanel />)
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
