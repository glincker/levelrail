import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { GlobalWindowsCard } from './GlobalWindowsCard'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => vi.unstubAllGlobals())

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status })

const view = { windows: [], status: { frozen: false } }

describe('GlobalWindowsCard', () => {
  it('saves a window and shows the server validation error', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'PUT'
          ? json(400, { error: 'windows[0]: bad cron' })
          : json(200, view),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<GlobalWindowsCard />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add window' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('bad cron')
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some(([, init]) => init?.method === 'PUT'),
      ).toBe(true),
    )
  })
})
