import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { BulkHealthDialog } from './BulkHealthDialog'

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    headers: { 'Content-Type': 'application/json' },
  })

describe('BulkHealthDialog', () => {
  it('saves answered paths and refuses one whose check changed', async () => {
    const reads: Record<string, number> = {}
    const puts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        const app = url.split('/')[4] ?? ''
        if (url.endsWith('/health-presets'))
          return Promise.resolve(json({ presets: [] }))
        if (url.endsWith('/discover'))
          return Promise.resolve(
            json({
              attempts: [{ path: '/health', success: app !== 'quiet' }],
            }),
          )
        if (init?.method === 'PUT') {
          puts.push(app)
          return Promise.resolve(json({ health: null }))
        }
        reads[app] = (reads[app] ?? 0) + 1
        const changed = app === 'raced' && reads[app] > 1
        return Promise.resolve(
          json({
            health: changed ? { readiness: { path: '/theirs' } } : null,
          }),
        )
      }),
    )
    renderWithQueryI18n(
      <BulkHealthDialog apps={['web', 'quiet', 'raced']} onClose={vi.fn()} />,
    )
    expect(await screen.findByText('No path answered')).toBeInTheDocument()
    await userEvent
      .setup()
      .click(screen.getByRole('button', { name: 'Apply selected (2)' }))
    expect(await screen.findByText('Saved')).toBeInTheDocument()
    expect(await screen.findByText(/^Skipped:/)).toBeInTheDocument()
    expect(puts).toEqual(['web'])
  })
})
