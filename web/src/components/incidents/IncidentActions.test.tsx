import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { IncidentDetail } from './IncidentDetail'
import { IncidentsPage } from './IncidentsPage'

const incident = {
  id: 'si_1',
  title: 'Site down',
  status: 'investigating',
  impact: 'none',
  source: 'monitor',
  internal_state: 'triggered',
  published: false,
  updated_at: '2026-01-01T00:00:00Z',
  starts_at: '2026-01-01T00:00:00Z',
}

describe('incident actions', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('resolves only after the confirm', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${url}`)
        return Promise.resolve(Response.json(incident))
      }),
    )
    renderWithQueryI18n(<IncidentDetail id="si_1" />)
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Resolve' }))
    expect(calls.some((c) => c.includes('/resolve'))).toBe(false)
    await user.click(
      await screen.findByRole('button', { name: 'Resolve incident' }),
    )
    await waitFor(() => {
      expect(calls.some((c) => c.includes('/resolve'))).toBe(true)
    })
  })

  it('offers to clear filters that match nothing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          Response.json(
            url.endsWith('/provider-status')
              ? { enabled: false, providers: [] }
              : [incident],
          ),
        ),
      ),
    )
    const onSearch = vi.fn()
    renderWithQueryI18n(
      <IncidentsPage search={{ state: 'resolved' }} onSearch={onSearch} />,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Clear filters' }),
    )
    expect(onSearch).toHaveBeenCalledWith({})
  })
})
