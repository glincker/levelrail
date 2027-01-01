import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { ProtectAllDialog } from './ProtectAllDialog'

const database = { kind: 'database', name: 'pg' }
const volume = { kind: 'volume', app_name: 'web', name: 'data' }

vi.mock('./ControlPlaneProtectRow', () => ({
  ControlPlaneProtectRow: () => <p>control plane row</p>,
}))

describe('ProtectAllDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('backs up every scheduled resource and reports each result', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (url.endsWith('/protect-all')) {
        const applied = (init?.body as string).includes('"apply":true')
        return Promise.resolve(
          new Response(
            JSON.stringify({
              applied,
              target_id: 't1',
              plan: [database, volume],
              done: applied ? [database, volume] : undefined,
            }),
          ),
        )
      }
      return Promise.resolve(
        url.includes('/volumes/')
          ? new Response(JSON.stringify({ error: 'volume is busy' }), {
              status: 409,
            })
          : new Response('{}', { status: 202 }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ProtectAllDialog
          open
          onOpenChange={() => undefined}
          targets={[{ id: 't1', name: 'offsite', provider: 's3' }]}
          defaults={{ schedule: '0 3 * * *', retain: 7, retain_days: 0 }}
          scratchCount={0}
        />
      </QueryClientProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Protect 2 resources' }),
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Back up now' }),
    )
    expect(await screen.findByText('Backup started')).toBeInTheDocument()
    expect(await screen.findByText('volume is busy')).toBeInTheDocument()
    expect(screen.getByText('control plane row')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/databases/pg/backups',
      expect.objectContaining({ method: 'POST' }),
    )
  })

  it('says an unreadable cron inline and asks for no plan', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            applied: false,
            target_id: 't1',
            plan: [database],
            sent: init?.body,
          }),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ProtectAllDialog
          open
          onOpenChange={() => undefined}
          targets={[{ id: 't1', name: 'offsite', provider: 's3' }]}
          defaults={{ schedule: '0 3 * * *', retain: 7, retain_days: 0 }}
          scratchCount={0}
        />
      </QueryClientProvider>,
    )
    await screen.findByRole('button', { name: 'Protect 1 resource' })
    const cron = screen.getByLabelText('Cron schedule')
    await userEvent.clear(cron)
    await userEvent.type(cron, 'abc')
    expect(screen.getByRole('alert')).toHaveTextContent('not a cron schedule')
    expect(cron).toHaveAttribute('aria-invalid', 'true')
    expect(screen.queryByText('Working out the plan...')).toBeNull()
    expect(screen.getByRole('button', { name: /^Protect/ })).toBeDisabled()
    const sent = fetchMock.mock.calls.map((c) => c[1]?.body as string)
    expect(sent.some((body) => body.includes('"abc"'))).toBe(false)
  })
})
