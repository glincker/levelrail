import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { MoveBackupTargetDialog } from './MoveBackupTargetDialog'
import type { BackupTarget } from '../types/backupTarget'

const target = { id: 'old', name: 'old bucket' } as BackupTarget

const plan = {
  plan_hash: 'h1',
  databases: ['main'],
  volumes: [],
  compose: [],
  stays: [{ kind: 'oplog capture', count: 1, names: ['mongo'] }],
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('MoveBackupTargetDialog', () => {
  it('says the targets did not load and retries', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response('{}', { status: 500 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithQueryI18n(<MoveBackupTargetDialog target={target} />)
    await user.click(screen.getByRole('button', { name: 'Move schedules' }))
    await user.click(await screen.findByRole('button', { name: 'Retry' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(2)
    })
  })

  it('previews, then moves with the plan hash', async () => {
    const bodies: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method !== 'POST') {
          return Promise.resolve(
            Response.json([target, { id: 'new', name: 'new bucket' }]),
          )
        }
        const body = JSON.parse(init.body as string) as { dry_run?: boolean }
        bodies.push(body)
        return Promise.resolve(
          Response.json({ ...plan, dry_run: !!body.dry_run }),
        )
      }),
    )
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <MoveBackupTargetDialog target={target} />
      </QueryClientProvider>,
    )
    await user.click(screen.getByRole('button', { name: 'Move schedules' }))
    await user.click(screen.getByRole('combobox'))
    await user.click(await screen.findByRole('option', { name: 'new bucket' }))
    expect(await screen.findByText(/oplog capture/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Move' }))
    await waitFor(() => {
      expect(bodies).toEqual([
        { to: 'new', dry_run: true },
        { to: 'new', plan_hash: 'h1' },
      ])
    })
  })

  it('re-runs the preview after a 409 and keeps the error', async () => {
    const bodies: unknown[] = []
    let previews = 0
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method !== 'POST') {
          return Promise.resolve(
            Response.json([target, { id: 'new', name: 'new bucket' }]),
          )
        }
        const body = JSON.parse(init.body as string) as { dry_run?: boolean }
        bodies.push(body)
        if (!body.dry_run) {
          return Promise.resolve(
            Response.json({ error: 'schedules changed' }, { status: 409 }),
          )
        }
        previews += 1
        return Promise.resolve(
          Response.json({ ...plan, plan_hash: `h${previews}`, dry_run: true }),
        )
      }),
    )
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <MoveBackupTargetDialog target={target} />
      </QueryClientProvider>,
    )
    await user.click(screen.getByRole('button', { name: 'Move schedules' }))
    await user.click(screen.getByRole('combobox'))
    await user.click(await screen.findByRole('option', { name: 'new bucket' }))
    await screen.findByText(/oplog capture/)
    const confirm = screen.getByRole('button', { name: 'Move' })
    await user.click(confirm)
    await waitFor(() => {
      expect(previews).toBe(2)
      expect(confirm).toBeEnabled()
    })
    expect(screen.getByRole('alert')).toHaveTextContent('schedules changed')
    await user.click(confirm)
    await waitFor(() => {
      expect(bodies).toContainEqual({ to: 'new', plan_hash: 'h2' })
    })
  })
})
