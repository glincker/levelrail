import { fireEvent, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { CloudflareAccounts } from './CloudflareAccounts'

afterEach(() => vi.unstubAllGlobals())

describe('CloudflareAccounts', () => {
  it('lists accounts and confirms before removing one', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            accounts: [
              { id: 'primary', name: 'Home', primary: true, zones: ['a.test'] },
              { id: 'cfa_1', name: 'Work', primary: false, zones: [] },
            ],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<CloudflareAccounts />)
    fireEvent.click(await screen.findByRole('button', { name: 'Remove Work' }))
    expect(await screen.findByText('Remove Work?')).toBeInTheDocument()
    expect(
      fetchMock.mock.calls.some(([, init]) => init?.method === 'DELETE'),
    ).toBe(false)
  })

  it('does not report zero zones for an account that was never listed', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('/cloudflare/zones')
                ? { zones: [{ id: 'z1', name: 'a.test' }] }
                : {
                    accounts: [
                      { id: 'primary', name: 'Home', primary: true, zones: [] },
                    ],
                  },
            ),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          ),
        ),
      ),
    )
    renderWithQueryI18n(<CloudflareAccounts />)
    expect(await screen.findByText('Zones: 1')).toBeInTheDocument()
    expect(screen.queryByText('Zones: 0')).toBeNull()
  })
})
