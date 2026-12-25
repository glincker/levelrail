import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { FormInbox } from './FormInbox'
import { exportUrl, submissionsQuery } from '../../queries/forms'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count }: { count: number }) => ({
    getTotalSize: () => count * 96,
    measureElement: () => undefined,
    getVirtualItems: () =>
      Array.from({ length: count }, (_, index) => ({
        index,
        key: index,
        start: index * 96,
      })),
  }),
}))

const page = {
  submissions: [
    {
      id: 7,
      fields: { email: 'ada@example.com', message: 'hello' },
      spam: false,
      created_at: '2026-10-20T10:00:00Z',
    },
    {
      id: 6,
      fields: { email: 'bot@example.com' },
      spam: true,
      spam_reason: 'honeypot',
      created_at: '2026-10-20T09:00:00Z',
    },
  ],
  next_before: 0,
}

async function renderInbox(client = createTestQueryClient()) {
  const root = createRootRoute()
  const index = createRoute({
    getParentRoute: () => root,
    path: '/',
    component: () => <FormInbox app="web" form="contact" />,
  })
  const router = createRouter({
    routeTree: root.addChildren([index]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await router.load()
  return render(
    <QueryClientProvider client={client}>
      <AllI18n>
        <RouterProvider router={router} />
      </AllI18n>
    </QueryClientProvider>,
  )
}

describe('FormInbox', () => {
  const fetchMock =
    vi.fn<(url: string, init?: RequestInit) => Promise<Response>>()
  beforeEach(() => {
    fetchMock.mockReset()
    fetchMock.mockImplementation((_url, init) => {
      if (init?.method === 'PUT')
        return Promise.resolve(new Response(null, { status: 204 }))
      return Promise.resolve(
        new Response(JSON.stringify(page), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => vi.unstubAllGlobals())

  it('lists submissions, labels spam with its reason and defaults to the not-spam filter', async () => {
    await renderInbox()
    expect(await screen.findByText('ada@example.com')).toBeInTheDocument()
    expect(screen.getByText('Filled the spam trap')).toBeInTheDocument()
    expect(String(fetchMock.mock.calls[0]?.[0])).toContain('spam=false')
  })

  it('searches through the server and offers a CSV export of the same filter', async () => {
    const user = userEvent.setup()
    await renderInbox()
    await screen.findByText('ada@example.com')
    await user.type(screen.getByLabelText('Search submissions'), 'ada')
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some((c) => String(c[0]).includes('q=ada')),
      ).toBe(true),
    )
    expect(
      screen.getByRole('link', { name: /export csv/i }).getAttribute('href'),
    ).toContain('/forms/contact/export?q=ada&spam=false')
  })

  it('flags a submission as spam with a PUT', async () => {
    const user = userEvent.setup()
    await renderInbox()
    await screen.findByText('ada@example.com')
    await user.click(
      screen.getAllByRole('button', { name: 'Mark as spam' })[0]!,
    )
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some(
          (c) =>
            c[1]?.method === 'PUT' &&
            String(c[0]).endsWith('/forms/contact/submissions/7/spam'),
        ),
      ).toBe(true),
    )
  })

  const writes = () =>
    fetchMock.mock.calls
      .filter((c) => c[1]?.method === 'PUT' || c[1]?.method === 'DELETE')
      .map((c) => `${c[1]?.method} ${String(c[0]).split('/submissions/')[1]}`)

  async function selectShown(user: ReturnType<typeof userEvent.setup>) {
    await screen.findByText('ada@example.com')
    await user.click(
      await screen.findByRole('checkbox', { name: 'Select all shown' }),
    )
    return screen.getByRole('group', { name: 'Bulk actions' })
  }

  it('marks only the ticked rows that are not spam yet', async () => {
    const user = userEvent.setup()
    await renderInbox()
    const bar = await selectShown(user)
    await user.click(within(bar).getByRole('button', { name: 'Mark as spam' }))
    expect(
      await screen.findByText('Marked 1 submission as spam.'),
    ).toBeInTheDocument()
    expect(writes()).toEqual(['PUT 7/spam'])
  })

  it('deletes only after a confirmation naming the count and form', async () => {
    const user = userEvent.setup()
    await renderInbox()
    const bar = await selectShown(user)
    await user.click(within(bar).getByRole('button', { name: 'Delete' }))
    expect(
      screen.getByText('Delete 2 submissions from contact?'),
    ).toBeInTheDocument()
    expect(screen.getByText(/cannot be undone/)).toBeInTheDocument()
    expect(writes()).toEqual([])
    await user.click(
      screen.getByRole('button', { name: 'Delete 2 submissions' }),
    )
    await waitFor(() => expect(writes()).toEqual(['DELETE 7', 'DELETE 6']))
  })

  it('forgets a delete question once its row leaves the list', async () => {
    let rows = page.submissions
    fetchMock.mockImplementation(() =>
      Promise.resolve(
        new Response(JSON.stringify({ submissions: rows, next_before: 0 })),
      ),
    )
    const user = userEvent.setup()
    const client = createTestQueryClient()
    await renderInbox(client)
    await screen.findByText('ada@example.com')
    await screen.findByRole('checkbox', { name: 'Select all shown' })
    await user.click(screen.getAllByRole('button', { name: 'Delete' })[0]!)
    const question = 'Delete 1 submission from contact?'
    expect(await screen.findByText(question)).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Export CSV of this search first' }),
    ).toHaveAttribute('href', '/api/v1/apps/web/forms/contact/export')

    rows = page.submissions.slice(1)
    await client.invalidateQueries()
    await waitFor(() =>
      expect(screen.queryByText(question)).not.toBeInTheDocument(),
    )
    rows = page.submissions
    await client.invalidateQueries()
    expect(await screen.findByText('ada@example.com')).toBeInTheDocument()
    expect(screen.queryByText(question)).not.toBeInTheDocument()
  })

  it('stops on a refusal, shows the server text and keeps the ticks', async () => {
    fetchMock.mockImplementation((_url, init) =>
      Promise.resolve(
        init?.method === 'DELETE'
          ? new Response(JSON.stringify({ error: 'not allowed' }), {
              status: 403,
            })
          : new Response(JSON.stringify(page)),
      ),
    )
    const user = userEvent.setup()
    await renderInbox()
    const bar = await selectShown(user)
    await user.click(within(bar).getByRole('button', { name: 'Delete' }))
    await user.click(
      screen.getByRole('button', { name: 'Delete 2 submissions' }),
    )
    expect(await screen.findByText(/Refused: not allowed/)).toBeInTheDocument()
    expect(writes()).toEqual(['DELETE 7'])
    await user.click(screen.getAllByRole('button', { name: 'Close' }).at(-1)!)
    expect(
      await screen.findByText('2 of 2 shown selected.'),
    ).toBeInTheDocument()
  })

  it('drops the selection when the filter changes', async () => {
    const user = userEvent.setup()
    await renderInbox()
    await selectShown(user)
    expect(screen.getByText('2 of 2 shown selected.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'All' }))
    expect(
      await screen.findByText('0 of 2 shown selected.'),
    ).toBeInTheDocument()
  })

  it('says older rows are left out while more pages exist', async () => {
    fetchMock.mockImplementation(() =>
      Promise.resolve(
        new Response(JSON.stringify({ ...page, next_before: 6 })),
      ),
    )
    await renderInbox()
    expect(
      await screen.findByText(/Older submissions are not loaded/),
    ).toBeInTheDocument()
  })
})

describe('forms query helpers', () => {
  it('builds the inbox query string', () => {
    expect(submissionsQuery('  a b ', 'spam', 12)).toBe(
      'q=a+b&spam=true&before=12&limit=50',
    )
    expect(submissionsQuery('', 'all')).toBe('limit=50')
  })

  it('escapes the app and form in the export link', () => {
    expect(exportUrl('my app', 'c/d', '', 'all')).toBe(
      '/api/v1/apps/my%20app/forms/c%2Fd/export',
    )
  })
})
