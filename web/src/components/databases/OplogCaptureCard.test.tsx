import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { DatabaseResource } from '../../types/databaseDetail'
import { OplogCaptureCard } from './OplogCaptureCard'

const abilities = vi.hoisted(() => ({ allowed: true }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => abilities.allowed }),
}))

const database: DatabaseResource = {
  name: 'docs',
  engine: 'mongodb',
  version: '7',
  node_is_local: true,
}

const targets = [{ id: 't1', name: 'offsite', provider: 'r2' }]

function stubApi(capture: Record<string, unknown>) {
  const calls: { method: string; body?: string }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      let body: unknown = targets
      if (/\/(backups|pitr-restores)$/.test(input)) body = []
      if (input.endsWith('/oplog-capture')) {
        calls.push({
          method: init?.method ?? 'GET',
          body: init?.body as string | undefined,
        })
        body = { engine: 'mongodb', restore_available: false, ...capture }
      }
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(body),
      })
    }),
  )
  return calls
}

afterEach(() => {
  abilities.allowed = true
  vi.unstubAllGlobals()
})

describe('OplogCaptureCard', () => {
  it('enables only after the confirm step', async () => {
    const calls = stubApi({ enabled: false })
    const user = userEvent.setup()
    renderWithQueryI18n(<OplogCaptureCard database={database} />)

    expect(
      screen.queryByRole('button', { name: 'Restore into new database' }),
    ).not.toBeInTheDocument()
    await screen.findByRole('option', { name: 'offsite' })
    await user.click(screen.getByRole('button', { name: 'Enable capture' }))
    expect(calls.some((c) => c.method === 'POST')).toBe(false)

    await user.click(
      await screen.findByRole('button', { name: 'Restart and enable' }),
    )
    await waitFor(() => {
      expect(calls.find((c) => c.method === 'POST')?.body).toBe(
        JSON.stringify({ target_id: 't1' }),
      )
    })
  })

  it('cannot save an emptied retention on an enabled capture', async () => {
    stubApi({ enabled: true, target_id: 't1', retention_days: 7 })
    const user = userEvent.setup()
    renderWithQueryI18n(<OplogCaptureCard database={database} />)

    await user.clear(await screen.findByDisplayValue('7'))
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  })

  it('lists gaps and the captured range', async () => {
    stubApi({
      enabled: true,
      target_id: 't1',
      retention_days: 7,
      captured_start: '2026-12-10T10:00:00Z',
      captured_end: '2026-12-10T11:00:00Z',
      gaps: [{ from: '2026-12-10T08:00:00Z', to: '2026-12-10T09:00:00Z' }],
    })
    renderWithQueryI18n(<OplogCaptureCard database={database} />)

    expect(await screen.findByText(/1 gap in the history/)).toBeInTheDocument()
    expect(screen.getByRole('listitem')).toBeInTheDocument()
    expect(screen.getByText('Captured range')).toBeInTheDocument()
  })

  it('offers a restore into a new database when history is captured', async () => {
    stubApi({
      enabled: true,
      target_id: 't1',
      restore_available: true,
      captured_start: '2026-12-10T10:00:00Z',
      captured_end: '2026-12-10T11:00:00Z',
    })
    renderWithQueryI18n(<OplogCaptureCard database={database} />)

    expect(
      await screen.findByRole('button', { name: 'Restore into new database' }),
    ).toBeDisabled()
    expect(screen.getByLabelText('New database name')).toHaveValue(
      'docs-restore',
    )
  })

  it('blocks the disable button without the ability', async () => {
    abilities.allowed = false
    stubApi({ enabled: true, target_id: 't1', retention_days: 7 })
    renderWithQueryI18n(<OplogCaptureCard database={database} />)

    expect(
      await screen.findByRole('button', { name: 'Disable capture' }),
    ).toHaveAttribute('aria-disabled', 'true')
  })
})
