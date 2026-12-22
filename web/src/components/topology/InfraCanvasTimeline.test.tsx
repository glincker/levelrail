import { useRef } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import InfraCanvasTimeline from './InfraCanvasTimeline'
import { landedCount, mapEvents, stepForKey, timeAt } from './mapTimeline'

const HOUR = 3_600_000

const page = (now: number) => ({
  since: '',
  until: '',
  next_cursor: '',
  items: [
    {
      id: 'd1',
      app: 'web',
      status: 'failed',
      started_at: new Date(now - 2 * HOUR).toISOString(),
      finished_at: new Date(now - 2 * HOUR).toISOString(),
    },
  ],
  alerts: [],
})

const nodes = [
  { id: 'n1', kind: 'app', label: 'web' },
] as unknown as ProjectTopologyNode[]

function Harness() {
  const root = useRef<HTMLDivElement>(null)
  return (
    <div>
      <div ref={root}>
        <button type="button" data-node-id="n1">
          web card
        </button>
      </div>
      <InfraCanvasTimeline projectId="p1" nodes={nodes} rootRef={root} />
    </div>
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('map timeline', () => {
  it('maps a slider position to the events landed by then', () => {
    const now = Date.parse('2026-12-20T12:00:00Z')
    const events = mapEvents([page(now) as never], now - 24 * HOUR, now)
    const step = HOUR / 4
    expect(landedCount(events, timeAt(96, 96, now, step))).toBe(1)
    expect(landedCount(events, timeAt(88, 96, now, step))).toBe(1)
    expect(landedCount(events, timeAt(87, 96, now, step))).toBe(0)
    expect(stepForKey('PageDown', 96, 96, 4)).toBe(92)
    expect(stepForKey('ArrowRight', 96, 96, 4)).toBe(96)
    expect(stepForKey('a', 5, 96, 4)).toBeNull()
  })

  it('steps with the keyboard, marks the card, and Live clears it', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(Response.json(page(Date.now())))),
    )
    renderWithQueryI18n(<Harness />)
    fireEvent.click(
      await screen.findByRole('button', { name: 'Scrub the last day' }),
    )
    await screen.findByText('1 event in this window')
    const slider = screen.getByRole<HTMLInputElement>('slider')
    const card = screen.getByRole('button', { name: 'web card' })
    fireEvent.keyDown(slider, { key: 'ArrowLeft' })
    expect(slider.value).toBe('95')
    await waitFor(() =>
      expect(card.getAttribute('data-map-mark')).toBe('failed'),
    )
    fireEvent.keyDown(slider, { key: 'Home' })
    await waitFor(() => expect(card.hasAttribute('data-map-mark')).toBe(false))
    fireEvent.click(screen.getByRole('button', { name: 'Live' }))
    expect(slider.value).toBe('96')
    expect(slider.getAttribute('aria-valuetext')).toBe('Now')
  })
})
