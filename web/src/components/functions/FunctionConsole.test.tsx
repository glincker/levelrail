import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../../test/NewSurfacesProviders'
import { jsonResponse } from '../../test/newSurfacesI18n'
import { FunctionConsole } from './FunctionConsole'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    search,
  }: {
    children: React.ReactNode
    search: { tab: string; from: string; to: string }
  }) => <a href={`?${new URLSearchParams(search).toString()}`}>{children}</a>,
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

it.each([
  [200, false],
  [404, true],
  [502, true],
])('links to the logs of a %i answer: %s', async (status, linked) => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        jsonResponse({
          request_id: 'r1',
          status,
          headers: {},
          body: 'answer',
          duration_ms: 1,
          cold_start: false,
          input_stored: false,
        }),
      ),
    ),
  )
  const user = userEvent.setup()
  render(
    <NewSurfacesProviders>
      <FunctionConsole name="hello" />
    </NewSurfacesProviders>,
  )
  await user.click(screen.getByRole('button', { name: 'Send' }))
  expect(
    await screen.findByRole('region', { name: 'Response' }),
  ).toBeInTheDocument()
  const link = screen.queryByRole('link', { name: 'Logs' })
  if (!linked) {
    expect(link).toBeNull()
    return
  }
  const query = new URLSearchParams(link?.getAttribute('href') ?? '')
  expect(query.get('tab')).toBe('search')
  expect(Date.parse(query.get('from') ?? '')).toBeLessThan(
    Date.parse(query.get('to') ?? ''),
  )
})

it('queues an async call, follows its attempts and offers a retry once dead', async () => {
  const call = {
    id: 'inv1',
    function: 'hello',
    source: 'api',
    method: 'GET',
    path: '/',
    body_bytes: 0,
    status: 'queued',
    attempts: 0,
    max_attempts: 5,
    next_attempt_at: '2026-10-21T12:00:00Z',
    created_at: '2026-10-21T12:00:00Z',
  }
  const dead = {
    ...call,
    status: 'dead',
    attempts: 5,
    last_status_code: 503,
    last_error: 'function answered 503',
  }
  const fetchMock = vi.fn((url: string, init?: RequestInit) =>
    Promise.resolve(
      init?.method === 'POST' && url.endsWith('/functions/hello/invocations')
        ? jsonResponse(call)
        : jsonResponse({ invocations: [{ ...call, id: 'other' }, dead] }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  const user = userEvent.setup()
  render(
    <NewSurfacesProviders>
      <FunctionConsole name="hello" />
    </NewSurfacesProviders>,
  )
  await user.click(screen.getByText('Async with retries'))
  await user.click(screen.getByRole('button', { name: 'Queue call' }))
  expect(await screen.findByText('Attempt 5 of 5')).toBeInTheDocument()
  expect(screen.getByText('function answered 503')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Retry now' }))
  expect(fetchMock).toHaveBeenCalledWith(
    '/api/v1/function-invocations/inv1/retry',
    {
      method: 'POST',
      headers: {
        'Idempotency-Key': expect.stringMatching(/^[0-9a-f]{32}$/) as string,
      },
    },
  )
})
