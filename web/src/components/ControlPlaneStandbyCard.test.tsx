import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ControlPlaneStandbyCard } from './ControlPlaneStandbyCard'
import { renderWithQueryI18n } from '../test/renderWithQuery'

const status = {
  target_id: '',
  interval_seconds: 300,
  stale_after_seconds: 900,
  state: 'off',
}

describe('ControlPlaneStandbyCard', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('links to backup targets when there are none', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string) =>
        Promise.resolve(Response.json(input.includes('standby') ? status : [])),
      ),
    )
    renderWithQueryI18n(<ControlPlaneStandbyCard />)

    expect(
      await screen.findByRole('link', { name: 'Add a backup target' }),
    ).toHaveAttribute('href', '/settings/backup-targets')
  })

  it('shows a failed target load with retry, never "no targets"', async () => {
    const fetchMock = vi.fn((input: string) =>
      Promise.resolve(
        input.includes('standby')
          ? new Response(JSON.stringify(status), { status: 200 })
          : new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<ControlPlaneStandbyCard />)

    const retry = await screen.findByRole('button', { name: 'Retry' })
    expect(screen.queryByText(/Add a backup target/)).not.toBeInTheDocument()
    const before = fetchMock.mock.calls.length
    fireEvent.click(retry)
    await waitFor(() =>
      expect(fetchMock.mock.calls.length).toBeGreaterThan(before),
    )
  })
})
