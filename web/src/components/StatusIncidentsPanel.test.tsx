import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQuery } from '@/test/renderWithQuery'
import { StatusIncidentsPanel } from './StatusIncidentsPanel'
import '@/test/allI18n'

describe('StatusIncidentsPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the maintenance window and affected components', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input as string
        if (url.endsWith('/incidents')) {
          return Promise.resolve(
            Response.json([
              {
                id: 'i1',
                kind: 'maintenance',
                title: 'Database upgrade',
                status: 'scheduled',
                impact: 'none',
                component_ids: ['c1'],
                starts_at: '2026-01-02T01:00:00Z',
                ends_at: '2026-01-02T02:00:00Z',
              },
            ]),
          )
        }
        if (url.endsWith('/components')) {
          return Promise.resolve(
            Response.json([{ id: 'c1', display_name: 'API gateway' }]),
          )
        }
        return Promise.resolve(Response.json([]))
      }),
    )
    renderWithQuery(<StatusIncidentsPanel />)
    expect(await screen.findByText(/^Window: /)).toBeInTheDocument()
    expect(await screen.findByText('Affected: API gateway')).toBeInTheDocument()
  })

  it('posts an update with the current status unless changed', async () => {
    const posted = vi.fn()
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === 'POST') posted(JSON.parse(init.body as string))
        return Promise.resolve(
          Response.json(
            (input as string).endsWith('/incidents')
              ? [
                  {
                    id: 'i2',
                    kind: 'incident',
                    title: 'Slow API',
                    status: 'monitoring',
                    impact: 'minor',
                    component_ids: [],
                  },
                ]
              : [],
          ),
        )
      }),
    )
    renderWithQuery(<StatusIncidentsPanel />)
    await userEvent.type(
      await screen.findByLabelText('Update message'),
      'Still watching',
    )
    await userEvent.click(screen.getByRole('button', { name: 'Post update' }))
    expect(posted).toHaveBeenCalledWith({
      status: 'monitoring',
      body: 'Still watching',
    })
  })

  it('mutes the picked apps for the maintenance window', async () => {
    const silenced = vi.fn()
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input as string
        if (url.endsWith('/alert-silences') && init?.method === 'POST') {
          silenced(JSON.parse(init.body as string))
        }
        return Promise.resolve(
          Response.json(
            url.endsWith('/components')
              ? [{ id: 'c1', kind: 'app', target: 'api', display_name: 'API' }]
              : init?.method === 'POST'
                ? {}
                : [],
          ),
        )
      }),
    )
    renderWithQuery(<StatusIncidentsPanel />)
    await userEvent.click(screen.getByRole('combobox', { name: 'Type' }))
    await userEvent.click(
      await screen.findByRole('option', { name: 'Scheduled maintenance' }),
    )
    await userEvent.type(screen.getByLabelText('Title'), 'Upgrade')
    await userEvent.type(screen.getByLabelText('Starts'), '2027-01-02T01:00')
    await userEvent.type(screen.getByLabelText('Ends'), '2027-01-02T02:00')
    await userEvent.click(await screen.findByRole('checkbox', { name: 'API' }))
    await userEvent.click(screen.getByRole('button', { name: 'Publish' }))
    await vi.waitFor(() => {
      expect(silenced).toHaveBeenCalledWith({
        matchers: { apps: ['api'] },
        starts_at: new Date('2027-01-02T01:00').toISOString(),
        ends_at: new Date('2027-01-02T02:00').toISOString(),
        reason: 'Status page maintenance: Upgrade',
      })
    })
  })

  it('lists resolved announcements without opening anything', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) =>
        Promise.resolve(
          Response.json(
            (input as string).endsWith('/incidents')
              ? [
                  {
                    id: 'old',
                    kind: 'incident',
                    title: 'Old outage',
                    status: 'resolved',
                    impact: 'minor',
                    component_ids: [],
                  },
                ]
              : [],
          ),
        ),
      ),
    )
    renderWithQuery(<StatusIncidentsPanel />)
    expect(await screen.findByText('Past announcements (1)')).toBeVisible()
    expect(screen.getByText('Old outage')).toBeVisible()
  })

  it('warns when the picked components sit on different pages', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input as string
        if (url.endsWith('/components')) {
          return Promise.resolve(
            Response.json([
              { id: 'c1', display_name: 'API gateway' },
              { id: 'c2', display_name: 'Billing' },
            ]),
          )
        }
        if (url.endsWith('/pages')) {
          return Promise.resolve(
            Response.json([{ id: 'p1', component_ids: ['c2'] }]),
          )
        }
        return Promise.resolve(Response.json([]))
      }),
    )
    renderWithQuery(<StatusIncidentsPanel />)
    await userEvent.click(
      await screen.findByRole('checkbox', { name: 'API gateway' }),
    )
    expect(screen.queryByText(/different status pages/)).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('checkbox', { name: 'Billing' }))
    expect(
      await screen.findByText(/different status pages/),
    ).toBeInTheDocument()
  })
})
