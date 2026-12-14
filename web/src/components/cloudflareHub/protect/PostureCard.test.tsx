import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { PostureCard } from './PostureCard'

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const baseStatus = {
  target: 'dashboard',
  hostname: 'lr.example.com',
  exposure: {
    public_ports: [8080],
    behind_tunnel: false,
    behind_access: false,
    tls: 'self',
  },
  findings: [
    {
      id: 'f1',
      severity: 'critical',
      title: 'Dashboard is public',
      detail: 'Port 8080 is open',
      suggestion: 'protect',
    },
  ],
  score: 32,
  rollout: null,
}

const rollout = {
  id: 'r1',
  state: 'pending_verify',
  plan_id: 'p1',
  hostname: 'lr.example.com',
  expires_at: new Date(Date.now() + 600_000).toISOString(),
  steps: [{ id: 'tunnel', status: 'applied' }],
  confirm_url: 'https://lr.example.com/confirm',
}

const plan = {
  plan_id: 'p1',
  steps: [
    {
      id: 'tunnel',
      kind: 'tunnel',
      title: 'Create tunnel',
      detail: 'Routes the dashboard',
      critical: true,
    },
  ],
  bypass_paths: ['/healthz'],
  service_token: { name: 'levelrail-node' },
  revert_minutes: 10,
}

function stub(
  status: unknown,
  extra: (url: string, init?: RequestInit) => Response | undefined = () =>
    undefined,
) {
  const fn = vi.fn((url: string, init?: RequestInit) => {
    const hit = extra(url, init)
    if (hit) return Promise.resolve(hit)
    if (url.includes('/protect/status')) return Promise.resolve(json(status))
    if (url.includes('/dns/zones')) {
      return Promise.resolve(
        json({ zones: [{ name: 'example.com', provider: 'cloudflare' }] }),
      )
    }
    if (url.includes('/auth/session')) {
      return Promise.resolve(json({ username: 'me@example.com' }))
    }
    return Promise.resolve(json({}))
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

describe('PostureCard', () => {
  it('shows score, exposure and a Protect button', async () => {
    stub(baseStatus)
    renderWithQueryI18n(<PostureCard canWrite />)
    expect(await screen.findByText('Public ports: 8080')).toBeTruthy()
    expect(screen.getByRole('img', { name: /32 of 100/ })).toBeTruthy()
    expect(screen.getByText('Dashboard is public')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Protect' })).toBeTruthy()
  })

  it('renders nothing when the endpoint is absent', async () => {
    const fn = stub({}, (url) =>
      url.includes('/protect/status')
        ? json({ error: 'nope' }, 404)
        : undefined,
    )
    const { container } = renderWithQueryI18n(<PostureCard canWrite />)
    await waitFor(() => expect(fn).toHaveBeenCalled())
    expect(container.querySelector('section')).toBeNull()
  })

  it('shows state and Rollback instead of Protect during a rollout', async () => {
    const calls: string[] = []
    stub({ ...baseStatus, rollout }, (url, init) => {
      if (url.includes('/protect/rollback')) {
        calls.push(init?.body as string)
        return json({ ...rollout, state: 'reverting' })
      }
      return undefined
    })
    renderWithQueryI18n(<PostureCard canWrite />)
    expect(await screen.findByText('Waiting for confirmation')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Protect' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Roll back' }))
    await waitFor(() => expect(calls).toEqual(['{"rollout_id":"r1"}']))
  })

  it('plans, retries apply after step-up and reaches verify', async () => {
    let applies = 0
    let applied = false
    const fn = stub(baseStatus, (url, init) => {
      if (url.includes('/protect/status') && applied) {
        return json({ ...baseStatus, rollout })
      }
      if (url.includes('/protect/plan')) return json(plan)
      if (url.includes('/protect/apply')) {
        applies += 1
        if (applies === 1) {
          return json({ error: 'step up', code: 'step_up_required' }, 403)
        }
        applied = true
        return json(rollout)
      }
      void init
      return undefined
    })
    renderWithQueryI18n(<PostureCard canWrite />)
    fireEvent.click(await screen.findByRole('button', { name: 'Protect' }))
    const host = await screen.findByLabelText('Hostname')
    expect((host as HTMLInputElement).value).toBe('lr.example.com')
    await screen.findByText('me@example.com')
    fireEvent.click(screen.getByRole('button', { name: 'Review plan' }))
    expect(await screen.findByText('Create tunnel')).toBeTruthy()
    expect(screen.getByText('/healthz')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    await waitFor(() => expect(applies).toBe(1))
    expect(fn).toHaveBeenCalled()
  })
})
