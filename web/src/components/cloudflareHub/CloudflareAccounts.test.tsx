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
})
