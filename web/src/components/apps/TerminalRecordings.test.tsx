import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { TerminalRecordings } from './TerminalRecordings'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

const json = (value: unknown, status = 200) =>
  new Response(JSON.stringify(value), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const list = {
  enabled: true,
  recordings: [
    {
      id: 'r1',
      app: 'web',
      actor: 'a@example.com',
      started_at: '2026-01-01T00:00:00Z',
      exit_code: 0,
      bytes: 10,
      masked_count: 0,
      state: 'complete',
    },
  ],
}

function renderRecordings(respond: (url: string, method: string) => Response) {
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
    Promise.resolve(
      respond(
        input instanceof Request ? input.url : input.toString(),
        init?.method ?? 'GET',
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  const view = render(
    <QueryClientProvider client={new QueryClient()}>
      <AllI18n>
        <TerminalRecordings name="web" />
      </AllI18n>
    </QueryClientProvider>,
  )
  return { fetchMock, view }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('TerminalRecordings', () => {
  it('renders nothing when replay is refused', async () => {
    const { fetchMock, view } = renderRecordings(() =>
      json({ error: 'forbidden' }, 403),
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    await waitFor(() => {
      expect(view.container).toBeEmptyDOMElement()
    })
  })

  it('offers a retry when the list fails to load', async () => {
    let calls = 0
    renderRecordings(() => {
      calls += 1
      return calls === 1 ? json({ error: 'boom' }, 500) : json(list)
    })
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: /retry/i }))
    expect(await screen.findByText('a@example.com')).toBeInTheDocument()
  })

  it('shows the server message when delete fails', async () => {
    renderRecordings((_url, method) =>
      method === 'DELETE'
        ? json({ error: 'recording not found' }, 404)
        : json(list),
    )
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Delete' }))
    await user.click(screen.getByRole('button', { name: 'Confirm delete' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'recording not found',
    )
  })

  it('offers a retry when a replay fails to load', async () => {
    let replays = 0
    renderRecordings((url) => {
      if (!url.includes('/r1')) return json(list)
      replays += 1
      return json({ error: 'boom' }, 500)
    })
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Replay' }))
    await user.click(await screen.findByRole('button', { name: /retry/i }))
    await waitFor(() => {
      expect(replays).toBe(2)
    })
  })
})
