import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import ManageTokens from './ManageTokens'

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const perms = [
  { name: 'Zone: DNS: Edit', optional: false, features: ['dns'] },
  { name: 'Zone: Cache Purge', optional: true, features: ['cache'] },
]
const list = {
  hub_token: {
    id: 'hub1',
    name: 'levelrail hub',
    status: 'active',
    expires_at: null,
    last_used_at: null,
    policies: [],
  },
  tokens: [
    {
      id: 't2',
      name: 'ci token',
      status: 'active',
      expires_at: null,
      issued_by_levelrail: true,
    },
  ],
}

type Call = { m: string; url: string; body?: Record<string, unknown> }

function stub(
  extra: (url: string, init?: RequestInit) => Response | undefined,
) {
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
      if (url.endsWith('/cloudflare/tokens')) return Promise.resolve(json(list))
      if (url.includes('/zones'))
        return Promise.resolve(
          json({
            zones: [{ id: 'z1', name: 'example.com', status: 'active' }],
          }),
        )
      return Promise.resolve(json({}))
    }),
  )
  return calls
}

describe('ManageTokens', () => {
  it('disables delete on the hub token with a reason', async () => {
    stub(() => undefined)
    renderWithQueryI18n(<ManageTokens perms={perms} accountId="a1" />)
    expect(await screen.findByText('ci token')).toBeTruthy()
    const buttons = screen.getAllByRole('button', { name: 'Delete' })
    expect((buttons[0] as HTMLButtonElement).disabled).toBe(true)
    expect((buttons[1] as HTMLButtonElement).disabled).toBe(false)
    expect(screen.getByText(/hub token is in use/i)).toBeTruthy()
  })

  it('stays quiet when the endpoint is absent', async () => {
    stub((url) =>
      url.endsWith('/cloudflare/tokens')
        ? json({ error: 'not implemented' }, 501)
        : undefined,
    )
    const { container } = renderWithQueryI18n(
      <ManageTokens perms={perms} accountId="a1" />,
    )
    await waitFor(() => expect(container.querySelector('section')).toBeNull())
  })

  it('shows the secret once after a dry run and create', async () => {
    const calls = stub((url, init) => {
      if (init?.method !== 'POST' || !url.endsWith('/cloudflare/tokens'))
        return undefined
      const body = JSON.parse(init.body as string) as { dry_run: boolean }
      return body.dry_run
        ? json({ critical: true, step_up: { required: false } })
        : json({ token: { id: 't9', value: 'secret-value-123' } })
    })
    renderWithQueryI18n(<ManageTokens perms={perms} accountId="a1" />)
    fireEvent.click(await screen.findByRole('button', { name: 'New token' }))
    fireEvent.click(await screen.findByRole('button', { name: 'DNS' }))
    fireEvent.click(screen.getByRole('button', { name: 'Whole account' }))
    fireEvent.click(screen.getByRole('button', { name: 'Create token' }))
    expect(await screen.findByText('secret-value-123')).toBeTruthy()
    expect(screen.getByText(/Copy this token now/)).toBeTruthy()
    const posts = calls.filter((c) => c.m === 'POST')
    expect(posts.map((p) => p.body?.dry_run)).toEqual([true, false])
    expect(posts[1]?.body?.permission_groups).toEqual(['Zone: DNS: Edit'])
    expect(posts[1]?.body?.resources).toEqual(['account'])
  })

  it('shows hub_token_in_use inline on delete', async () => {
    stub((_url, init) =>
      init?.method === 'DELETE'
        ? json({ error: 'hub_token_in_use', message: 'in use' }, 409)
        : undefined,
    )
    renderWithQueryI18n(<ManageTokens perms={perms} accountId="a1" />)
    const del = await screen.findAllByRole('button', { name: 'Delete' })
    fireEvent.click(del[1] as HTMLElement)
    fireEvent.click(await screen.findByRole('button', { name: 'Delete token' }))
    expect(
      await screen.findByText('The hub token is in use and cannot be deleted.'),
    ).toBeTruthy()
  })

  it('opens step-up before the real create and keeps Create disabled', async () => {
    const calls = stub((url, init) => {
      if (init?.method !== 'POST' || !url.endsWith('/cloudflare/tokens'))
        return undefined
      const body = JSON.parse(init.body as string) as { dry_run: boolean }
      return body.dry_run
        ? json({
            critical: true,
            step_up: { required: true, reason: 'wide scope' },
          })
        : json({ token: { id: 't9', value: 'secret-value-123' } })
    })
    renderWithQueryI18n(<ManageTokens perms={perms} accountId="a1" />)
    fireEvent.click(await screen.findByRole('button', { name: 'New token' }))
    fireEvent.click(await screen.findByRole('button', { name: 'DNS' }))
    fireEvent.click(screen.getByRole('button', { name: 'Whole account' }))
    fireEvent.click(screen.getByRole('button', { name: 'Create token' }))
    expect(await screen.findByText(/wide scope/)).toBeTruthy()
    const posts = calls.filter((c) => c.m === 'POST')
    expect(posts.map((p) => p.body?.dry_run)).toEqual([true])
    const create = screen.getByRole('button', {
      name: /Creating/,
      hidden: true,
    })
    expect((create as HTMLButtonElement).disabled).toBe(true)
  })

  it('uses a fixed label for the copy button, not the secret', async () => {
    stub((url, init) => {
      if (init?.method !== 'POST' || !url.endsWith('/cloudflare/tokens'))
        return undefined
      const body = JSON.parse(init.body as string) as { dry_run: boolean }
      return body.dry_run
        ? json({ critical: true, step_up: { required: false } })
        : json({ token: { id: 't9', value: 'secret-value-123' } })
    })
    renderWithQueryI18n(<ManageTokens perms={perms} accountId="a1" />)
    fireEvent.click(await screen.findByRole('button', { name: 'New token' }))
    fireEvent.click(await screen.findByRole('button', { name: 'DNS' }))
    fireEvent.click(screen.getByRole('button', { name: 'Whole account' }))
    fireEvent.click(screen.getByRole('button', { name: 'Create token' }))
    expect(
      await screen.findByRole('button', { name: 'Copy token' }),
    ).toBeTruthy()
  })

  it('shows invalid_resource inline', async () => {
    stub((url, init) =>
      init?.method === 'POST' && url.endsWith('/cloudflare/tokens')
        ? json({ error: 'bad', code: 'invalid_resource' }, 400)
        : undefined,
    )
    renderWithQueryI18n(<ManageTokens perms={perms} accountId="a1" />)
    fireEvent.click(await screen.findByRole('button', { name: 'New token' }))
    fireEvent.click(await screen.findByRole('button', { name: 'DNS' }))
    fireEvent.click(screen.getByRole('button', { name: 'Whole account' }))
    fireEvent.click(screen.getByRole('button', { name: 'Create token' }))
    expect(await screen.findByText(/resource is not valid/)).toBeTruthy()
  })
})
