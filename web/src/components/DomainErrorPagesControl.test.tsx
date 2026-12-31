import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DomainErrorPagesControl } from './DomainErrorPagesControl'
import { createTestQueryClient } from '@/test/testQueryClient'
// Sets react-i18next's instance, so it must stay after the component imports.
import '@/test/allI18n'

// Enforcement is covered by DomainMaintenanceControl.test.tsx; here the
// control's own states are under test, so the domain counts as enforced.
vi.mock('./domains/EnforcementGate', () => ({
  EnforcedBadge: ({ children }: { children: React.ReactNode }) => children,
  EnforcementNote: () => null,
}))

const undo = vi.hoisted(() => ({ run: null as null | (() => void) }))
vi.mock('@/components/ui/toast', async (orig) => ({
  ...(await orig<typeof import('@/components/ui/toast')>()),
  toastUndo: (opts: { onUndo?: () => void }) => {
    undo.run = opts.onUndo ?? null
  },
}))

function requestUrlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input
  if (input instanceof URL) return input.toString()
  return input.url
}

function fakeJsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function renderControl() {
  const queryClient = createTestQueryClient()
  render(
    <QueryClientProvider client={queryClient}>
      <DomainErrorPagesControl appName="demo-app" domain="app.example.com" />
    </QueryClientProvider>,
  )
}

describe('DomainErrorPagesControl', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('shows "No custom error pages" when nothing is configured', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<(input: RequestInfo | URL) => Promise<Response>>(() =>
        Promise.resolve(
          fakeJsonResponse({ domain: 'app.example.com', pages: [] }),
        ),
      ),
    )

    renderControl()

    expect(await screen.findByText('No custom error pages')).toBeInTheDocument()
  })

  it('shows the configured-count badge once pages exist', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<(input: RequestInfo | URL) => Promise<Response>>(() =>
        Promise.resolve(
          fakeJsonResponse({
            domain: 'app.example.com',
            pages: [{ status_code: 404, body: '<h1>not found</h1>' }],
          }),
        ),
      ),
    )

    renderControl()

    expect(await screen.findByText('1 custom error page')).toBeInTheDocument()
  })

  it('PUTs the status_code/body fields on save', async () => {
    const fetchMock = vi.fn<
      (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
    >((input, init) => {
      const url = requestUrlOf(input)
      if (!url.includes('/error-pages')) {
        throw new Error(`unexpected fetch: ${url}`)
      }
      if (init?.method === 'PUT') {
        return Promise.resolve(
          fakeJsonResponse({
            domain: 'app.example.com',
            pages: [{ status_code: 404, body: '<h1>not found</h1>' }],
          }),
        )
      }
      return Promise.resolve(
        fakeJsonResponse({ domain: 'app.example.com', pages: [] }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)

    renderControl()

    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('button', { name: /add error page/i }),
    )
    await user.click(screen.getByRole('combobox'))
    await user.click(await screen.findByRole('option', { name: '404' }))
    await user.type(screen.getByLabelText('Custom HTML'), '<h1>not found</h1>')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const putCall = fetchMock.mock.calls.find(
        ([, init]) => init?.method === 'PUT',
      )
      expect(putCall).toBeDefined()
      const body = JSON.parse((putCall?.[1]?.body as string) ?? '{}') as {
        status_code: number
        body: string
      }
      expect(body.status_code).toBe(404)
      expect(body.body).toBe('<h1>not found</h1>')
    })
  })

  it('DELETEs with the status_code query param when removing one page', async () => {
    const fetchMock = vi.fn<
      (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
    >((input, init) => {
      const url = requestUrlOf(input)
      if (init?.method === 'DELETE') {
        expect(url).toContain('status_code=404')
        return Promise.resolve(
          fakeJsonResponse({ domain: 'app.example.com', pages: [] }),
        )
      }
      return Promise.resolve(
        fakeJsonResponse({
          domain: 'app.example.com',
          pages: [{ status_code: 404, body: '<h1>not found</h1>' }],
        }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)

    renderControl()

    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: /manage/i }))
    await user.click(await screen.findByRole('button', { name: 'Remove' }))

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([, init]) => init?.method === 'DELETE'),
      ).toBe(true)
    })

    await waitFor(() => expect(undo.run).not.toBeNull())
    undo.run?.()
    await waitFor(() => {
      const put = fetchMock.mock.calls.find(
        ([, init]) => init?.method === 'PUT',
      )
      expect(put?.[1]?.body).toContain('<h1>not found</h1>')
    })
  })
})

describe('failed load', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('offers a retry and never reports the setting as off', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    renderControl()
    expect(
      await screen.findByRole('button', { name: /retry/i }),
    ).toBeInTheDocument()
    expect(screen.queryByText('No custom error pages')).not.toBeInTheDocument()
  })
})
