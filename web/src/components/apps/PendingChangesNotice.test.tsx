import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { PendingChangesNotice } from './PendingChangesNotice'
import { jsonResponse, renderWithProviders } from '../stacks/stacksTestUtils'

afterEach(() => {
  vi.unstubAllGlobals()
})

const released = {
  released_at: '2026-12-20T10:00:00Z',
  stopped: true,
  readable: true,
  waiting: 1,
  changes: [{ kind: 'env', keys: ['A'], since: 'now' }],
  can_release: false,
  message: 'web starts on its released settings',
}

function stubReleased(overrides: object) {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      init?.method === 'POST'
        ? jsonResponse({ name: 'web' })
        : jsonResponse({
            pending: false,
            changes: [],
            apply_action: 'restart',
            released: { ...released, ...overrides },
          }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  renderWithProviders(<PendingChangesNotice appName="web" />)
  return fetchMock
}

describe('PendingChangesNotice', () => {
  it('starts a stopped app on its released settings and offers no release to a member', async () => {
    const fetchMock = stubReleased({})
    fireEvent.click(
      await screen.findByRole('button', { name: /startReleased/ }),
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith('/api/v1/apps/web/start', {
        method: 'POST',
      })
    })
    expect(screen.queryByRole('button', { name: /releaseAndStart/ })).toBeNull()
  })

  it('releases only after a confirm, bound to the shown plan', async () => {
    const fetchMock = stubReleased({ can_release: true, plan: 'p1' })
    fireEvent.click(
      await screen.findByRole('button', { name: /releaseAndStart/ }),
    )
    const dialog = await screen.findByRole('dialog')
    expect(fetchMock).not.toHaveBeenCalledWith(
      expect.stringContaining('/start'),
      expect.anything(),
    )
    fireEvent.click(
      within(dialog).getByRole('button', { name: /releaseAndStart/ }),
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/start?release_changes=p1',
        { method: 'POST' },
      )
    })
  })

  it('shows nothing when no changes are pending', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        jsonResponse({ pending: false, changes: [], apply_action: 'restart' }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithProviders(<PendingChangesNotice appName="web" />)
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(screen.queryByRole('status')).toBeNull()
  })

  it('applies pending changes from the button', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? jsonResponse({})
          : jsonResponse({
              pending: true,
              changes: [
                { kind: 'env', keys: ['A', 'B'], since: 'now' },
                { kind: 'shared', keys: ['STRIPE_KEY'], since: 'now' },
              ],
              apply_action: 'restart',
            }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithProviders(<PendingChangesNotice appName="web" />)
    await screen.findByText(/env: A, B; .*shared: STRIPE_KEY$/)
    fireEvent.click(await screen.findByRole('button'))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith('/api/v1/apps/web/apply-pending', {
        method: 'POST',
      })
    })
  })
})
