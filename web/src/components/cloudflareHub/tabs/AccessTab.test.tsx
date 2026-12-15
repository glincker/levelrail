import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import AccessTab from './AccessTab'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

const hub: CloudflareHub = {
  connected: true,
  help: { token_url: '', recommended_permissions: [] },
}
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const include = (over: Record<string, unknown> = {}) => ({
  emails: ['a@x.com'],
  email_domains: [],
  idp_ids: [],
  everyone: false,
  ...over,
})
const app = (over: Record<string, unknown> = {}) => ({
  id: 'app1',
  name: 'Wiki',
  domain: 'wiki.example.com',
  type: 'self_hosted',
  session_duration: '24h',
  levelrail_managed: true,
  policies: [{ id: 'p1', name: 'p', decision: 'allow', include: include() }],
  app: { name: 'wiki', domain: 'wiki.example.com' },
  ...over,
})
const list = (apps: unknown[] = [app()], cloudflare = 'ok') => ({
  team_domain: 'team.cloudflareaccess.com',
  apps,
  idps: [{ id: 'i1', name: 'GitHub', type: 'github' }],
  sources: { cloudflare },
})

type Handler = (url: string, init?: RequestInit) => Response | undefined
type Call = { m: string; url: string; body?: Record<string, unknown> }

function stub(extra: Handler, data: unknown = list()) {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push({
        m: init?.method ?? 'GET',
        url,
        body: init?.body
          ? (JSON.parse(init.body as string) as Record<string, unknown>)
          : undefined,
      })
      const res = extra(url, init)
      if (res) return Promise.resolve(res)
      if (url.includes('/grants/me'))
        return Promise.resolve(json({ root: true, effective: [] }))
      if (url.endsWith('/access/apps')) return Promise.resolve(json(data))
      return Promise.resolve(json({}))
    }),
  )
  return calls
}

const plan = (over: Record<string, unknown> = {}) =>
  json({ plan: {}, critical: false, step_up: { required: false }, ...over })

describe('AccessTab', () => {
  it('lists an app with rule, decision, session, managed and linked chips', async () => {
    stub(() => undefined)
    renderWithQueryI18n(<AccessTab hub={hub} canWrite />)
    expect(await screen.findByText('wiki.example.com')).toBeTruthy()
    expect(screen.getByText('a@x.com')).toBeTruthy()
    expect(screen.getByText('Allow')).toBeTruthy()
    expect(screen.getByText('Session 24h')).toBeTruthy()
    expect(screen.getByText('Managed by Levelrail')).toBeTruthy()
    expect(screen.getByText('App wiki')).toBeTruthy()
  })

  it('tolerates a missing team_domain and lists self-hosted domains', async () => {
    const { team_domain: omitted, ...rest } = list([
      app({ self_hosted_domains: ['wiki2.example.com', 'wiki.example.com'] }),
    ])
    void omitted
    stub(() => undefined, rest)
    renderWithQueryI18n(<AccessTab hub={hub} canWrite />)
    expect(await screen.findByText('wiki2.example.com')).toBeTruthy()
  })

  it('shows the setup empty state when Access is not set up', async () => {
    stub(() => undefined, { ...list([], 'not_set_up'), team_domain: null })
    renderWithQueryI18n(<AccessTab hub={hub} canWrite />)
    expect(
      await screen.findByText('Cloudflare Access is not set up'),
    ).toBeTruthy()
    expect(
      screen
        .getByRole('link', { name: 'Open Zero Trust' })
        .getAttribute('href'),
    ).toBe('https://one.dash.cloudflare.com')
  })

  it('quietly says no access on missing_grant', async () => {
    stub((url) =>
      url.endsWith('/access/apps')
        ? json({ error: 'missing_grant', message: 'no' }, 403)
        : undefined,
    )
    renderWithQueryI18n(<AccessTab hub={hub} canWrite />)
    expect(
      await screen.findByText('You do not have access to Cloudflare Access.'),
    ).toBeTruthy()
  })

  it('requires a rule entry and maps invalid_access_rule and access_app_exists', async () => {
    let n = 0
    const calls = stub((url, init) => {
      if (!(init?.method === 'POST' && url.endsWith('/access/apps')))
        return undefined
      n += 1
      return n === 1
        ? json({ error: 'invalid_access_rule', message: 'x' }, 400)
        : json({ error: 'access_app_exists', message: 'x' }, 409)
    })
    renderWithQueryI18n(<AccessTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Protect a host'))
    fireEvent.change(await screen.findByLabelText('Host'), {
      target: { value: 'new.example.com' },
    })
    const preview = () =>
      screen.getByText('Preview changes').closest('button') as HTMLButtonElement
    expect(preview().disabled).toBe(true)
    const emails = screen.getByLabelText('Emails')
    fireEvent.change(emails, { target: { value: 'bad' } })
    fireEvent.keyDown(emails, { key: 'Enter' })
    expect(screen.getByText('Enter a valid email address.')).toBeTruthy()
    fireEvent.change(emails, { target: { value: 'b@x.com' } })
    fireEvent.keyDown(emails, { key: 'Enter' })
    expect(preview().disabled).toBe(false)
    fireEvent.click(preview())
    expect(await screen.findByText(/cannot allow everyone/)).toBeTruthy()
    fireEvent.click(preview())
    expect(
      await screen.findByText('That host is already protected.'),
    ).toBeTruthy()
    expect(calls.find((c) => c.m === 'POST')?.body).toMatchObject({
      domain: 'new.example.com',
      session_duration: '24h',
      dry_run: true,
    })
  })

  it('treats a widening patch as critical and a narrowing one as not', async () => {
    let widens = true
    stub((_url, init) =>
      init?.method === 'PATCH'
        ? plan({
            plan: {
              changes: [{ field: 'rule', from: ['a@x.com'], to: ['b@x.com'] }],
              widens,
            },
            critical: widens,
            step_up: { required: widens },
          })
        : undefined,
    )
    renderWithQueryI18n(<AccessTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Edit'))
    const emails = await screen.findByLabelText('Emails')
    fireEvent.change(emails, { target: { value: 'b@x.com' } })
    fireEvent.keyDown(emails, { key: 'Enter' })
    fireEvent.click(screen.getByText('Preview changes'))
    expect(await screen.findByText('Critical')).toBeTruthy()
    expect(screen.getByText(/lets more people in/)).toBeTruthy()
    widens = false
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'Wiki 2' },
    })
    fireEvent.click(screen.getByText('Preview changes'))
    await waitFor(() => expect(screen.queryByText('Critical')).toBeNull())
    expect(screen.queryByText(/lets more people in/)).toBeNull()
  })

  it('offers Edit anyway for an unmanaged app, then sends force', async () => {
    const calls = stub(
      (_url, init) => {
        if (init?.method !== 'PATCH') return undefined
        const body = JSON.parse(init.body as string) as { force?: boolean }
        return body.force
          ? plan({ plan: { changes: [{ field: 'name', from: 'W', to: 'X' }] } })
          : json({ error: 'access_app_unmanaged', message: 'x' }, 409)
      },
      list([app({ levelrail_managed: false })]),
    )
    renderWithQueryI18n(<AccessTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Edit'))
    fireEvent.change(await screen.findByLabelText('Name'), {
      target: { value: 'X' },
    })
    fireEvent.click(screen.getByText('Preview changes'))
    fireEvent.click(await screen.findByText('Edit anyway'))
    expect(await screen.findByText('What will happen')).toBeTruthy()
    expect(calls.filter((c) => c.m === 'PATCH').at(-1)?.body).toMatchObject({
      force: true,
      dry_run: true,
    })
  })

  it('warns that removing Access makes the host reachable by anyone', async () => {
    stub((_url, init) =>
      init?.method === 'DELETE'
        ? plan({
            plan: {
              delete: { id: 'app1', domain: 'wiki.example.com' },
              exposes: { domain: 'wiki.example.com', public: true },
            },
            critical: true,
            step_up: { required: true },
          })
        : undefined,
    )
    renderWithQueryI18n(<AccessTab hub={hub} canWrite />)
    fireEvent.click(
      await screen.findByLabelText('Remove Access from wiki.example.com'),
    )
    expect(
      await screen.findByText(
        'This makes wiki.example.com reachable by anyone.',
      ),
    ).toBeTruthy()
  })
})
