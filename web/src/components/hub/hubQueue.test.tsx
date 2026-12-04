import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { parseHubSearch } from '../../lib/hubSearch'
import { hubQueueUrl, type HubQueueItem } from '../../queries/hubQueue'
import { HubQueueRow } from './HubQueueRow'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))

const item: HubQueueItem = {
  id: 'dep_1',
  kind: 'build',
  state: 'waiting',
  app: 'shop',
  deploy_id: 'dep_1',
  since: '2026-01-01T00:00:00Z',
  age_seconds: 90,
  blocker: { code: 'memory_pressure' },
  can_cancel: true,
  cancel_path: '/api/v1/apps/shop/deploys/dep_1/cancel',
}

describe('hub queue', () => {
  it('names the blocker and offers cancel only when allowed', () => {
    const onCancel = vi.fn()
    const { rerender } = renderWithQueryI18n(
      <ul>
        <HubQueueRow item={item} onCancel={onCancel} />
      </ul>,
    )
    expect(screen.getByText('Held by memory pressure')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Cancel/ }))
    expect(onCancel).toHaveBeenCalledWith(item)
    rerender(
      <ul>
        <HubQueueRow
          item={{ ...item, can_cancel: false }}
          onCancel={onCancel}
        />
      </ul>,
    )
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('keeps filters in the URL and maps them to the API query', () => {
    expect(
      parseHubSearch({ view: 'queue', blocker: 'slot', app: '', junk: 'x' }),
    ).toEqual({ blocker: 'slot' })
    expect(parseHubSearch({ view: 'runners' })).toEqual({ view: 'runners' })
    expect(hubQueueUrl({ type: 'build', state: 'waiting' })).toBe(
      '/api/v1/hub/queue?kind=build&state=waiting',
    )
  })
})
