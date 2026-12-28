import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { downloadCsv } from '@/lib/csvExport'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { IncidentsPage } from './IncidentsPage'

vi.mock('@/lib/csvExport', () => ({ downloadCsv: vi.fn() }))

const row = (id: string, title: string, internal_state: string) => ({
  id,
  title,
  internal_state,
  status: 'investigating',
  impact: 'none',
  source: 'monitor',
  published: false,
  updated_at: '2026-01-01T00:00:00Z',
  starts_at: '2026-01-01T00:00:00Z',
})

describe('IncidentsPage export', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('writes only the filtered incidents', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          Response.json(
            url.endsWith('/provider-status')
              ? { enabled: false, providers: [] }
              : [row('1', 'Down', 'triggered'), row('2', 'Fixed', 'resolved')],
          ),
        ),
      ),
    )
    renderWithQueryI18n(
      <IncidentsPage search={{ state: 'resolved' }} onSearch={vi.fn()} />,
    )
    const button = await screen.findByRole('button', { name: 'Export CSV' })
    await waitFor(() => {
      expect(button).toBeEnabled()
    })
    fireEvent.click(button)
    const rows = vi.mocked(downloadCsv).mock.calls[0]?.[1] ?? []
    expect(rows).toHaveLength(2)
    expect(rows[1]?.[0]).toBe('Fixed')
  })
})
