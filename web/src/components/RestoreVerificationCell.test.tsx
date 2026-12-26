import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { RestoreVerificationCell } from './RestoreVerificationCell'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'operator', can: () => true }),
}))

afterEach(() => vi.unstubAllGlobals())

const reply = (status: number, body: unknown) =>
  vi.fn(() => Promise.resolve(new Response(JSON.stringify(body), { status })))

describe('RestoreVerificationCell', () => {
  it('shows verdict, checksum and probe counts', async () => {
    vi.stubGlobal(
      'fetch',
      reply(200, {
        restore_id: 'r1',
        verdict: 'pass',
        reason: 'ok',
        checksum_state: 'matched',
        table_count: 4,
        row_estimate: 90,
        duration_ms: 1200,
        created_at: '2026-01-01T00:00:00Z',
      }),
    )
    renderWithQueryI18n(
      <RestoreVerificationCell databaseName="db" restoreId="r1" finished />,
    )
    expect(await screen.findByText('Verified')).toBeInTheDocument()
    expect(screen.getByText(/4 tables/)).toBeInTheDocument()
  })

  it('verifies again and refetches the report', async () => {
    const report = (verdict: string, at: string) =>
      new Response(
        JSON.stringify({
          verdict,
          reason: '',
          checksum_state: 'matched',
          table_count: 1,
          row_estimate: 1,
          duration_ms: 1,
          created_at: at,
        }),
        { status: 200 },
      )
    let posted = false
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          posted = true
          return Promise.resolve(new Response('{}', { status: 202 }))
        }
        return Promise.resolve(
          posted ? report('pass', 'b') : report('fail', 'a'),
        )
      }),
    )
    renderWithQueryI18n(
      <RestoreVerificationCell databaseName="db" restoreId="r3" finished />,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Verify again' }))
    expect(await screen.findByText('Verified')).toBeInTheDocument()
  })

  it('says nothing is recorded on 404', async () => {
    vi.stubGlobal('fetch', reply(404, { error: 'none' }))
    renderWithQueryI18n(
      <RestoreVerificationCell databaseName="db" restoreId="r2" finished />,
    )
    expect(await screen.findByText('Not verified')).toBeInTheDocument()
  })
})
