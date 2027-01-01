import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, it, vi } from 'vitest'
import AfterRestoreNotice from './AfterRestoreNotice'

vi.mock('react-i18next', async (original) => ({
  ...(await original<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('./TakeBackPanel', () => ({ TakeBackPanel: () => null }))

const item = {
  name: 'newer-1',
  container_id: 'c1',
  server_id: '',
  app: 'newer',
  main: true,
  reason: 'service_deleted',
  image: 'img:1',
  running: true,
  kept: false,
  details_known: true,
  ports: [80],
  volumes: [],
}

afterEach(() => vi.unstubAllGlobals())

it('needs the typed name to remove and refuses to close while undecided', async () => {
  const fetchMock = vi.fn<
    (url: string, init?: RequestInit) => Promise<Response>
  >(() =>
    Promise.resolve(
      Response.json({
        state: 'open',
        review_id: 'r1',
        items: [item],
        undecided: 1,
        ended_moves: [
          { kind: 'app', name: 'blog', stopped: true },
          { kind: 'app', name: 'shop', stopped: false },
        ],
      }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AfterRestoreNotice />
    </QueryClientProvider>,
  )

  await userEvent.click(await screen.findByRole('button', { name: 'review' }))
  expect(await screen.findByRole('button', { name: 'done' })).toBeDisabled()
  expect(screen.getByText('moveEndedStopped')).toBeInTheDocument()
  expect(screen.getByText('moveEnded')).toBeInTheDocument()

  await userEvent.click(screen.getByRole('button', { name: 'remove' }))
  const confirm = screen.getAllByRole('button', { name: 'remove' }).at(-1)
  expect(confirm).toBeDisabled()
  await userEvent.type(screen.getByRole('textbox'), 'newer-1')
  expect(confirm).toBeEnabled()
  await userEvent.click(confirm as HTMLElement)

  await waitFor(() => {
    const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
    expect(post?.[0]).toBe(
      '/api/v1/system/after-restore/containers/newer-1/remove',
    )
    expect(JSON.parse(post?.[1]?.body as string)).toEqual({
      server_id: '',
      container_id: 'c1',
      confirm: 'newer-1',
    })
  })
})

it('offers a retry when the review cannot be read', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(Response.json({ error: 'boom' }, { status: 500 })),
    ),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AfterRestoreNotice />
    </QueryClientProvider>,
  )
  expect(await screen.findByText('loadError')).toBeInTheDocument()
  expect(screen.getAllByRole('button').length).toBeGreaterThan(0)
})
