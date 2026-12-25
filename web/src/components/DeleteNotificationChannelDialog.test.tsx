import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { fakeAlerting } from '@/test/fakeAlerting'
import { createTestQueryClient } from '@/test/testQueryClient'
import { setStoredUsername } from '../lib/authStore'
import type { NotificationChannel } from '../types/notificationChannel'
import { DeleteNotificationChannelDialog } from './DeleteNotificationChannelDialog'

const access = vi.hoisted(() => ({ root: true }))
vi.mock('../hooks/useIsRoot', () => ({
  useRootAnswer: () => ({ root: access.root, failed: false }),
}))

afterEach(() => {
  access.root = true
  vi.unstubAllGlobals()
})

const channel: NotificationChannel = {
  id: 'old',
  name: 'Old Slack',
  kind: 'slack',
  notify_url: 'https://hooks.example/secret',
  enabled: true,
  interactive_approvals: false,
  has_interactive_secret: false,
  notify_device_login: false,
  notify_device_login_expired: false,
  created_at: '2026-09-01T10:00:00Z',
  updated_at: '2026-09-01T10:00:00Z',
}

async function open(
  api: ReturnType<typeof fakeAlerting>,
  shown: NotificationChannel = channel,
) {
  setStoredUsername('dana')
  vi.stubGlobal('fetch', api.fetch)
  const root = createRootRoute()
  const index = createRoute({
    getParentRoute: () => root,
    path: '/',
    component: () => <DeleteNotificationChannelDialog channel={shown} />,
  })
  const pages = ['/other', '/login'].map((path) =>
    createRoute({
      getParentRoute: () => root,
      path,
      component: () => null,
    }),
  )
  const router = createRouter({
    routeTree: root.addChildren([index, ...pages]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await router.load()
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AllI18n>,
  )
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Delete' }))
  return { user, router }
}

describe('DeleteNotificationChannelDialog', () => {
  it('lists the uses, then moves them and deletes', async () => {
    const api = fakeAlerting()
    const { user } = await open(api)

    expect(
      await screen.findByText('1 alert rule, 1 deploy message, 1 route'),
    ).toBeInTheDocument()
    expect(document.body.textContent).not.toContain('secret')
    await user.selectOptions(
      screen.getByLabelText('Replacement channel'),
      'new',
    )
    await user.click(
      screen.getByRole('button', { name: 'Move them to Discord and delete' }),
    )

    await vi.waitFor(() => {
      expect(api.state.channels).not.toContain('old')
    })
  })

  it('keeps the dialog and says so when the test message fails', async () => {
    const api = fakeAlerting({ fail: { 'POST /new/test': 502 } })
    const { user } = await open(api)

    await screen.findByText('1 alert rule, 1 deploy message, 1 route')
    await user.selectOptions(
      screen.getByLabelText('Replacement channel'),
      'new',
    )
    await user.click(
      screen.getByRole('button', { name: 'Move them to Discord and delete' }),
    )

    expect(
      await screen.findByText(/The test message failed, nothing was moved/),
    ).toBeInTheDocument()
    expect(api.state.channels).toContain('old')
  })

  it('offers a plain delete when nothing uses the channel', async () => {
    const api = fakeAlerting({ apps: [] })
    api.state.routes = []
    const { user } = await open(api)

    await screen.findByText(/No alert rule, deploy message or route/)
    expect(screen.queryByLabelText('Replacement channel')).toBeNull()
    const buttons = screen.getAllByRole('button', { name: 'Delete' })
    await user.click(buttons[buttons.length - 1] as HTMLElement)

    await vi.waitFor(() => {
      expect(api.state.channels).not.toContain('old')
    })
  })

  it('does not call a channel unused for a caller who may not see all', async () => {
    access.root = false
    const api = fakeAlerting({ apps: [] })
    api.state.routes = []
    await open(api)

    expect(
      await screen.findByText(/Only apps and routes visible to you/),
    ).toBeInTheDocument()
    expect(screen.queryByText(/No alert rule, deploy message/)).toBeNull()
    expect(
      screen.getByRole('button', { name: 'Delete anyway' }),
    ).toBeInTheDocument()
  })

  it('warns about notices that are lost with the channel', async () => {
    await open(fakeAlerting(), { ...channel, interactive_approvals: true })

    expect(
      await screen.findByText(/chat approvals or device sign-in notices/),
    ).toBeInTheDocument()
  })

  it('blocks leaving while busy, but lets an ended session reach login', async () => {
    const api = fakeAlerting({ hang: ['POST /new/test'] })
    const { user, router } = await open(api)

    await screen.findByText('1 alert rule, 1 deploy message, 1 route')
    await user.selectOptions(
      screen.getByLabelText('Replacement channel'),
      'new',
    )
    await user.click(
      screen.getByRole('button', { name: 'Move them to Discord and delete' }),
    )

    void router.navigate({ href: '/other' })
    await user.click(await screen.findByRole('button', { name: 'Stay' }))
    expect(router.state.location.pathname).toBe('/')

    void router.navigate({ to: '/login' })
    await vi.waitFor(() => {
      expect(router.state.location.pathname).toBe('/login')
    })
  })
})
