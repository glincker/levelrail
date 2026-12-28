import { Suspense, type ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { Route } from './approvals/index'

vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
  useRouter: () => ({}),
  useRouterState: ({
    select,
  }: {
    select: (s: { location: { searchStr: string } }) => unknown
  }) => select({ location: { searchStr: '' } }),
}))

const approval = {
  id: 'a1',
  service_name: 'shop',
  environment_id: 'production',
  action: 'deploy',
  image: 'nginx:1.27',
  status: 'pending',
  requested_by_type: 'user',
  requested_by: 'u1',
  requested_by_name: 'Sam',
  created_at: '2026-12-18T00:00:00Z',
  expires_at: '2026-12-19T00:00:00Z',
}

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

// Refuses the first decision with step_up_required, accepts the retry.
function stubApi(verb: 'approve' | 'reject') {
  const bodies: (BodyInit | null | undefined)[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url.endsWith(`/${verb}`)) {
        bodies.push(init?.body)
        if (bodies.length === 1) {
          return Promise.resolve(
            json(403, {
              error: 'fresh step-up needed',
              code: 'step_up_required',
            }),
          )
        }
        const done = { ...approval, status: `${verb}d` }
        return Promise.resolve(
          json(200, verb === 'approve' ? { approval: done } : done),
        )
      }
      if (url.endsWith('/auth/step-up')) {
        return Promise.resolve(
          init?.method === 'POST'
            ? json(200, { action: 'manage' })
            : json(200, { methods: ['password'], grant_ttl_seconds: 300 }),
        )
      }
      return Promise.resolve(json(200, { approvals: [approval] }))
    }),
  )
  return bodies
}

function renderPage() {
  const Page = Route.options.component
  if (!Page) throw new Error('route has no component')
  renderWithQueryI18n(
    <Suspense fallback={null}>
      <Page />
    </Suspense>,
  )
}

async function confirmStepUp(user: ReturnType<typeof userEvent.setup>) {
  await user.type(await screen.findByLabelText(/password/i), 'pw')
  expect(screen.queryByText('fresh step-up needed')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Confirm' }))
}

describe('approvals page step up', () => {
  // The status filter lives in the URL, and there is no router here.
  beforeEach(() => {
    vi.spyOn(Route, 'useSearch').mockReturnValue({})
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('asks for a step up, then retries the approval once', async () => {
    const calls = stubApi('approve')
    const user = userEvent.setup()
    renderPage()

    const [approve] = await screen.findAllByRole('button', { name: 'Approve' })
    await user.click(approve as HTMLElement)
    await confirmStepUp(user)

    await waitFor(() => {
      expect(calls).toHaveLength(2)
    })
  })

  it('asks for a step up on reject and keeps the reason on retry', async () => {
    const calls = stubApi('reject')
    const user = userEvent.setup()
    renderPage()

    const [reject] = await screen.findAllByRole('button', { name: 'Reject' })
    await user.click(reject as HTMLElement)
    await user.type(await screen.findByRole('textbox'), 'not yet')
    const dialogButtons = screen.getAllByRole('button', { name: /^Reject/ })
    await user.click(dialogButtons[dialogButtons.length - 1] as HTMLElement)
    await confirmStepUp(user)

    await waitFor(() => {
      expect(calls).toHaveLength(2)
    })
    expect(calls[1]).toBe(JSON.stringify({ reason: 'not yet' }))
  })
})
