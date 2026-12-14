import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { SyncStrip } from './SyncStrip'

afterEach(() => vi.unstubAllGlobals())

describe('SyncStrip cooldown', () => {
  it('disables Sync now and counts down after a 429 sync_too_soon', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'POST'
            ? new Response(JSON.stringify({ error: 'sync_too_soon' }), {
                status: 429,
                headers: {
                  'Content-Type': 'application/json',
                  'Retry-After': '42',
                },
              })
            : new Response(JSON.stringify({ runs: [] }), {
                status: 200,
                headers: { 'Content-Type': 'application/json' },
              }),
        ),
      ),
    )
    renderWithQueryI18n(<SyncStrip canWrite />)
    fireEvent.click(await screen.findByRole('button', { name: 'Sync now' }))
    const wait = await screen.findByRole('button', {
      name: /Sync again in 4\ds/,
    })
    expect((wait as HTMLButtonElement).disabled).toBe(true)
    expect(screen.queryByRole('alert')).toBeNull()
  })
})
