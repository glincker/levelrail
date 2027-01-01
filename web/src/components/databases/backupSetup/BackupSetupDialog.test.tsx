import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../../i18n'
import type { DatabaseResource } from '../../../types/databaseDetail'
import { BackupSetupDialog } from './BackupSetupDialog'

const database = { name: 'mongo', engine: 'mongodb' } as DatabaseResource
const targets = [{ id: 't1', name: 'offsite', provider: 's3', bucket: 'b' }]

describe('BackupSetupDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('confirms the restart before turning MongoDB capture on', async () => {
    const writes: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method && init.method !== 'GET') writes.push(url)
        let body: unknown = {}
        if (url.endsWith('/backup-targets')) {
          body = targets.map((t) => ({ ...t, provider: 'aws' }))
        } else if (url.endsWith('/oplog-capture')) {
          body = { enabled: false }
        } else if (url.includes('/coverage')) {
          body = { defaults: { retain: 7 } }
        } else if (url.includes('/backups/health')) {
          body = { resources: [] }
        } else if (url.endsWith('/backups')) {
          const record = { id: 'b1', status: 'succeeded' }
          body = init?.method === 'POST' ? record : [record]
        }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BackupSetupDialog
          database={database}
          open
          onOpenChange={() => undefined}
        />
      </QueryClientProvider>,
    )
    await screen.findByRole('radio', { name: /offsite/ })
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    await userEvent.click(screen.getByRole('button', { name: /minutes/i }))
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    await userEvent.click(screen.getByRole('button', { name: /save and/i }))

    await screen.findByText(/The database restarts/)
    expect(writes).toEqual([])
    await userEvent.click(
      screen.getByRole('button', { name: 'Restart and enable' }),
    )
    await vi.waitFor(() => {
      expect(writes.some((u) => u.endsWith('/oplog-capture'))).toBe(true)
    })
  })

  function stubPostgres(state: { dump: string }) {
    const writes: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        const write = init?.method !== undefined && init.method !== 'GET'
        if (write) writes.push(url)
        let body: unknown = {}
        if (url.endsWith('/backup-targets')) {
          body = targets.map((t) => ({ ...t, provider: 'aws' }))
        } else if (url.endsWith('/pitr')) {
          body = { enabled: false }
        } else if (url.includes('/coverage')) {
          body = { defaults: { retain: 7 } }
        } else if (url.includes('/backups/health')) {
          body = { resources: [] }
        } else if (url.endsWith('/backups')) {
          const record = { id: 'b1', status: state.dump }
          body = write ? record : writes.includes(url) ? [record] : []
        }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    return writes
  }

  async function saveMinutes() {
    const view = render(
      <QueryClientProvider client={new QueryClient()}>
        <BackupSetupDialog
          database={{ name: 'pg', engine: 'postgres' } as DatabaseResource}
          open
          onOpenChange={() => undefined}
        />
      </QueryClientProvider>,
    )
    await screen.findByRole('radio', { name: /offsite/ })
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    await userEvent.click(screen.getByRole('button', { name: /minutes/i }))
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    await userEvent.click(screen.getByRole('button', { name: /save and/i }))
    return view
  }

  it('confirms the restart before turning point-in-time recovery on', async () => {
    const writes = stubPostgres({ dump: 'running' })
    await saveMinutes()
    await screen.findByText(/The database restarts/)
    expect(writes).toEqual([])
  })

  it('turns point-in-time recovery on only after the first dump ends, even when closed', async () => {
    const state = { dump: 'running' }
    const writes = stubPostgres(state)
    const view = await saveMinutes()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Restart and enable' }),
    )
    await screen.findByText(/turns on after this backup finishes/)
    expect(writes.some((u) => u.endsWith('/backups'))).toBe(true)
    expect(writes.some((u) => u.endsWith('/pitr'))).toBe(false)
    view.unmount()
    state.dump = 'succeeded'
    await vi.waitFor(
      () => {
        expect(writes.some((u) => u.endsWith('/pitr'))).toBe(true)
      },
      { timeout: 8000 },
    )
  }, 15000)
})
