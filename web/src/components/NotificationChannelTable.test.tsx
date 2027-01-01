import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../test/renderInRouter'
import { NotificationChannelTable } from './NotificationChannelTable'
import '@/test/allI18n'

let canWrite = false
vi.mock('../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => canWrite }),
}))

vi.mock('./notifications/TestChannelsDialog', () => ({
  default: () => <p>test all dialog</p>,
}))

describe('NotificationChannelTable', () => {
  it('shows why a failing channel fails', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        Response.json([
          {
            id: 'd',
            channel_id: 'a',
            trigger: 'alert',
            success: false,
            error: 'webhook answered HTTP 404',
            created_at: '2026-01-01T00:00:00Z',
          },
        ]),
      ),
    )
    await renderInRouter(
      <NotificationChannelTable
        channels={[
          {
            id: 'a',
            name: 'ops',
            kind: 'slack',
            notify_url: 'https://example.test/x',
            enabled: true,
            failing_streak: 2,
            interactive_approvals: false,
            has_interactive_secret: false,
            notify_device_login: false,
            notify_device_login_expired: false,
            created_at: '2026-01-01T00:00:00Z',
            updated_at: '2026-01-01T00:00:00Z',
          },
        ]}
      />,
    )
    expect(
      (await screen.findAllByText(/webhook answered HTTP 404/))[0],
    ).toBeInTheDocument()
    vi.unstubAllGlobals()
  })

  it('opens the test all dialog on demand', async () => {
    await renderInRouter(
      <NotificationChannelTable
        channels={[
          {
            id: 'a',
            name: 'ops',
            kind: 'slack',
            notify_url: 'https://example.test/x',
            enabled: true,
            interactive_approvals: false,
            has_interactive_secret: false,
            notify_device_login: false,
            notify_device_login_expired: false,
            created_at: '2026-01-01T00:00:00Z',
            updated_at: '2026-01-01T00:00:00Z',
          },
        ]}
      />,
    )
    expect(screen.queryByText('test all dialog')).not.toBeInTheDocument()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Test all' }),
    )
    expect(await screen.findByText('test all dialog')).toBeInTheDocument()
  })

  it('keeps the outcome of a test on screen', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        // A fresh body per call: other reads on mount would drain a shared one.
        Promise.resolve(
          Response.json({ error: 'webhook refused' }, { status: 502 }),
        ),
      ),
    )
    await renderInRouter(
      <NotificationChannelTable
        channels={[
          {
            id: 'a',
            name: 'ops',
            kind: 'slack',
            notify_url: 'https://example.test/x',
            enabled: true,
            interactive_approvals: false,
            has_interactive_secret: false,
            notify_device_login: false,
            notify_device_login_expired: false,
            created_at: '2026-01-01T00:00:00Z',
            updated_at: '2026-01-01T00:00:00Z',
          },
        ]}
      />,
    )
    const [test] = await screen.findAllByRole('button', { name: 'Test' })
    await userEvent.click(test as HTMLElement)
    expect(
      (await screen.findAllByText(/Last test failed at .*webhook refused/))[0],
    ).toBeInTheDocument()
    vi.unstubAllGlobals()
  })

  it('makes a channel the default route with one request', async () => {
    canWrite = true
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? Response.json({ id: 'r1' }, { status: 201 })
          : Response.json([]),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const channel = {
      id: 'a',
      name: 'ops',
      kind: 'slack' as const,
      notify_url: 'https://example.test/x',
      enabled: true,
      interactive_approvals: false,
      has_interactive_secret: false,
      notify_device_login: false,
      notify_device_login_expired: false,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }
    await renderInRouter(<NotificationChannelTable channels={[channel]} />)
    const buttons = await screen.findAllByRole('button', {
      name: 'Send all other alerts to ops',
    })
    await userEvent.click(buttons[0] as HTMLElement)
    const posts = fetchMock.mock.calls.filter((c) => c[1]?.method === 'POST')
    expect(posts).toHaveLength(1)
    expect(JSON.parse(posts[0]?.[1]?.body as string)).toMatchObject({
      default: true,
      channel_id: 'a',
    })
    canWrite = false
    vi.unstubAllGlobals()
  })

  it('filters channels by name or kind', async () => {
    const base = {
      notify_url: 'https://example.test/x',
      enabled: true,
      interactive_approvals: false,
      has_interactive_secret: false,
      notify_device_login: false,
      notify_device_login_expired: false,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }
    await renderInRouter(
      <NotificationChannelTable
        channels={[
          { ...base, id: 'a', name: 'ops', kind: 'slack' },
          { ...base, id: 'b', name: 'pager', kind: 'discord' },
        ]}
      />,
    )
    await userEvent.type(
      await screen.findByRole('searchbox', { name: 'Filter the list' }),
      'discord',
    )
    expect(screen.queryAllByText('pager').length).toBeGreaterThan(0)
    expect(screen.queryByText('ops')).not.toBeInTheDocument()
  })
})
