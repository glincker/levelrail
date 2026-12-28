import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { SecretRequestView } from '../components/secretShare/SecretRequestView'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SecretRequestView', () => {
  it('sends every field once and confirms without showing the values', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? new Response(null, { status: 204 })
          : new Response(
              JSON.stringify({
                app: 'web',
                fields: ['API_KEY'],
                requested_by: 'dana',
                expires_at: '2030-01-01T00:00:00Z',
              }),
              { headers: { 'Content-Type': 'application/json' } },
            ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<SecretRequestView token="abc" />)
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('API_KEY'), 'hunter2')
    await user.click(screen.getByRole('button', { name: 'Send' }))
    expect(await screen.findByText(/link is now used/)).toBeInTheDocument()
    expect(screen.queryByDisplayValue('hunter2')).not.toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})
