import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { AppLinksPanel } from './AppLinksPanel'

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('AppLinksPanel', () => {
  it('shows the empty state, adds a link and removes it', async () => {
    let links: { id: number; app: string; label: string; url: string }[] = []
    const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        const b = JSON.parse(init.body as string) as {
          label: string
          url: string
        }
        links = [{ id: 1, app: 'web', ...b }]
      } else if (init?.method === 'DELETE') {
        links = []
      }
      return Promise.resolve(json({ app: 'web', links, max: 5 }))
    })
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<AppLinksPanel appName="web" />)
    expect(await screen.findByText(/No links yet/)).toBeInTheDocument()

    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Label'), 'Runbook')
    await user.type(screen.getByLabelText('HTTPS URL'), 'http://x.test')
    expect(screen.getByRole('button', { name: 'Add link' })).toBeDisabled()
    await user.clear(screen.getByLabelText('HTTPS URL'))
    await user.type(screen.getByLabelText('HTTPS URL'), 'https://x.test/r')
    await user.click(screen.getByRole('button', { name: 'Add link' }))
    expect(await screen.findByText('Runbook')).toBeInTheDocument()

    await user.click(
      screen.getByRole('button', { name: 'Remove link Runbook' }),
    )
    expect(await screen.findByText('Remove the link Runbook?')).toBeVisible()
    expect(links).toHaveLength(1)
    await user.click(screen.getByRole('button', { name: 'Remove' }))
    await waitFor(() =>
      expect(screen.getByText(/No links yet/)).toBeInTheDocument(),
    )
  })

  it('shows an error state', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ error: 'x' }, 500))),
    )
    renderWithQueryI18n(<AppLinksPanel appName="web" />)
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
