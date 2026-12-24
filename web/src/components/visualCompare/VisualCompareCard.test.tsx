import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { VisualCompare } from '../../queries/visualCompare'
import VisualCompareCard from './VisualCompareCard'

const same: VisualCompare = {
  state: 'ok',
  from: { deploy_id: 'a', image_url: '/a.jpg', width: 640, height: 400 },
  to: { deploy_id: 'b', image_url: '/b.jpg', width: 640, height: 400 },
  changed: true,
  changed_percent: 12.5,
  min_change_percent: 1,
  areas: [{ x: 0.5, y: 0.25, width: 0.25, height: 0.5 }],
}

function renderWith(body: VisualCompare) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(body), { status: 200 })),
    ),
  )
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <VisualCompareCard appName="web" from="a" to="b" />
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('VisualCompareCard', () => {
  it('moves the divider and marks the changed area on the picture', async () => {
    const { container } = renderWith(same)
    const slider = await screen.findByRole('slider')
    fireEvent.change(slider, { target: { value: '25' } })
    expect(container.querySelector('clipPath rect')?.getAttribute('x')).toBe(
      '160',
    )
    const area = container.querySelector('svg > rect')
    expect(area?.getAttribute('x')).toBe('320')
    expect(area?.getAttribute('height')).toBe('200')
  })

  it('says why a deploy has no picture and offers no slider', async () => {
    renderWith({
      ...same,
      state: 'no_picture',
      from: { deploy_id: 'a', reason: 'auth_wall' },
      changed: false,
      areas: [],
    })
    expect(
      await screen.findByText('Skipped: the page needs a login.'),
    ).toBeTruthy()
    expect(screen.queryByRole('slider')).toBeNull()
  })
})
