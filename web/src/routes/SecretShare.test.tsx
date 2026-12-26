import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { SecretShareView } from '../components/secretShare/SecretShareView'

afterEach(() => {
  vi.unstubAllGlobals()
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('SecretShareView', () => {
  it('peeks without consuming, then shows the value once after the click', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? json({ value: 'hunter2' })
          : json({ exists: true, expires_at: '2030-01-01T00:00:00Z' }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<SecretShareView token="abc" />)
    const button = await screen.findByRole('button', { name: 'Show the value' })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    await userEvent.setup().click(button)
    expect(await screen.findByTestId('shared-value')).toHaveTextContent(
      'hunter2',
    )
    expect(screen.getByText('This link is now used')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Copy' })).toBeInTheDocument()
  })

  it('shows the gone state on a 404', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ error: 'not found' }, 404))),
    )
    renderWithQueryI18n(<SecretShareView token="abc" />)
    expect(
      await screen.findByText(/invalid, already used or expired/),
    ).toBeInTheDocument()
  })
})
