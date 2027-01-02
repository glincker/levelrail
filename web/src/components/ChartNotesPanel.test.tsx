import { fireEvent, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Toaster } from '@/components/ui/toast'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { ChartNotesPanel } from './ChartNotesPanel'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ChartNotesPanel', () => {
  it('sends no delete when a note deletion is undone', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(
        Response.json({
          max_chars: 200,
          notes: [
            {
              id: 'n1',
              at: '2026-10-19T10:00:00Z',
              text: 'sale started',
              author: 'ada',
              created_at: '2026-10-19T10:00:00Z',
            },
          ],
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <>
        <ChartNotesPanel
          appName="web"
          range={{
            from: new Date('2026-10-19T00:00:00Z'),
            to: new Date('2026-10-20T00:00:00Z'),
          }}
        />
        <Toaster />
      </>,
    )
    const name = 'Delete note: sale started'
    fireEvent.click(await screen.findByRole('button', { name }))
    expect(screen.queryByRole('button', { name })).toBeNull()
    fireEvent.click(await screen.findByRole('button', { name: 'Undo' }))
    expect(await screen.findByRole('button', { name })).toBeTruthy()
    expect(
      fetchMock.mock.calls.some(([, init]) => init?.method === 'DELETE'),
    ).toBe(false)
  })
})
