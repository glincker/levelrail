import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DomainClientCertControl } from './DomainClientCertControl'
import { renderWithProviders } from '@/test/proxyTestUtils'

describe('DomainClientCertControl', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('never sends a pasted private key', async () => {
    const fetchMock = vi.fn<
      (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
    >(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve({ domain: 'app.example.com', required: false }),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(
      <DomainClientCertControl appName="web" domain="app.example.com" />,
    )

    await user.click(
      await screen.findByRole('button', {
        name: /require a client certificate/i,
      }),
    )
    await user.type(
      screen.getByLabelText(/ca certificate/i),
      '-----BEGIN PRIVATE KEY-----',
    )
    await user.click(screen.getByRole('button', { name: /^save$/i }))

    expect(screen.getByText(/contains a private key/i)).toBeInTheDocument()
    expect(
      fetchMock.mock.calls.some(([, init]) => init?.method === 'PUT'),
    ).toBe(false)
  })

  it('sends confirm only after the server-wide effect is accepted', async () => {
    const fetchMock = vi.fn<
      (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
    >(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve({ domain: 'app.example.com', required: false }),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(
      <DomainClientCertControl appName="web" domain="app.example.com" />,
    )
    const puts = () =>
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'PUT')

    await user.click(
      await screen.findByRole('button', {
        name: /require a client certificate/i,
      }),
    )
    await user.type(screen.getByLabelText(/ca certificate/i), 'a ca bundle')
    await user.click(screen.getByRole('button', { name: /^save$/i }))

    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent(/strict SNI/)
    expect(puts()).toHaveLength(0)

    await user.click(within(dialog).getByRole('button', { name: /^save$/i }))
    await waitFor(() => expect(puts()).toHaveLength(1))
    expect(puts()[0]?.[1]?.body).toContain('"confirm":true')
  })
})
