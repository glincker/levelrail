import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { MirrorHealthPanel } from './MirrorHealthPanel'

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('MirrorHealthPanel', () => {
  it('shows each mirror with its status', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json({
            channel: 'stable',
            mirrors: [
              {
                entry: 'a.example/lr',
                ok: true,
                tag: '1.7.0',
                latency_ms: 40,
                behind: false,
              },
              {
                entry: 'b.example/lr',
                ok: true,
                tag: '1.6.9',
                latency_ms: 90,
                behind: true,
              },
              {
                entry: 'c.example/lr',
                ok: false,
                latency_ms: 8000,
                behind: false,
                error: 'timeout',
              },
            ],
          }),
        ),
      ),
    )
    renderWithQueryI18n(<MirrorHealthPanel />)
    expect(await screen.findByText('a.example/lr')).toBeVisible()
    expect(screen.getByText('Behind')).toBeInTheDocument()
    expect(screen.getByText('Unreachable')).toBeInTheDocument()
    expect(screen.getByText('timeout')).toBeInTheDocument()
  })

  it('shows empty and error states', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ channel: 'stable', mirrors: [] }))),
    )
    const first = renderWithQueryI18n(<MirrorHealthPanel />)
    expect(await screen.findByText(/No fallback mirrors/)).toBeInTheDocument()
    first.unmount()
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ error: 'x' }, 500))),
    )
    renderWithQueryI18n(<MirrorHealthPanel />)
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
