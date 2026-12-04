import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { reorderedRoutes } from '../../queries/alertRoutes'
import type { AlertRoute } from '../../types/alertRoutes'
import { AlertRoutePreviewCard } from './AlertRoutePreviewCard'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

const route = (id: string, position: number): AlertRoute => ({
  id,
  name: id,
  position,
  enabled: true,
  default: false,
  continue: false,
  channel_id: 'c1',
})

describe('alert routing', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('renumbers equal positions when a route moves up', () => {
    const changed = reorderedRoutes([route('a', 0), route('b', 0)], 'b', -1)
    expect(changed.map((r) => [r.id, r.position])).toEqual([
      ['b', 10],
      ['a', 20],
    ])
  })

  it('previews who would get an alert', async () => {
    const urls: string[] = []
    vi.stubGlobal('fetch', (input: string) => {
      urls.push(input)
      const body = input.includes('/preview')
        ? { deliver: [], skipped: [], inbox_only: true }
        : []
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(body),
      })
    })
    const user = userEvent.setup()
    renderWithQueryI18n(<AlertRoutePreviewCard channels={[]} />)
    await user.click(screen.getByRole('button', { name: 'Preview' }))
    expect(await screen.findByText(/only the inbox/i)).toBeTruthy()
    await waitFor(() => {
      expect(urls).toContain('/api/v1/alert-routes/preview?severity=critical')
    })
  })
})
