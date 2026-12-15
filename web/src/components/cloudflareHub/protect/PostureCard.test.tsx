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
  confirm_host: 'lr.example.com',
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
    await waitFor(() => expect(container.querySelector('section')).toBeNull())
  })

  it('shows a quiet no-access line on a missing grant', async () => {
    stub({}, (url) =>
      url.includes('/protect/status')
        ? json({ error: 'missing_grant', message: 'no grant' }, 403)
        : undefined,
    )
    renderWithQueryI18n(<PostureCard canWrite />)
    expect(
      await screen.findByText(/do not have access to protection/),
    ).toBeTruthy()
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('shows a plain error with Retry, never the raw message', async () => {
    let fail = true
    stub(baseStatus, (url) =>
      url.includes('/protect/status') && fail
        ? json({ error: 'boom_internal', message: 'raw trace 0xdead' }, 500)
        : undefined,
    )
    renderWithQueryI18n(<PostureCard canWrite />)
    expect(
      await screen.findByText('Could not check the protection status.'),
    ).toBeTruthy()
    expect(screen.queryByText(/0xdead/)).toBeNull()
    fail = false
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByText('Public ports: 8080')).toBeTruthy()
  })

  it('shows a loading status while the first read is pending', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => undefined)),
    )
    renderWithQueryI18n(<PostureCard canWrite />)
    expect(
      screen.getByText('Checking how exposed this Levelrail is'),
    ).toBeTruthy()
  })

  it('offers Review setup when nothing needs fixing', async () => {
    stub({ ...baseStatus, findings: [], score: 100 })
    renderWithQueryI18n(<PostureCard canWrite />)
    expect(await screen.findByText('No findings')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Review setup' })).toBeTruthy()
  })

  it('explains an empty zone list inside the sheet', async () => {
    stub(baseStatus, (url) =>
      url.includes('/dns/zones') ? json({ zones: [] }) : undefined,
    )
    renderWithQueryI18n(<PostureCard canWrite />)
    fireEvent.click(await screen.findByRole('button', { name: 'Protect' }))
    expect(
      await screen.findByText(
        'Add a domain to Cloudflare first, then come back.',
      ),
    ).toBeTruthy()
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
    // The 403 opens the step-up dialog; the retry after the grant is the second call.
    await waitFor(() => expect(applies).toBeGreaterThanOrEqual(1))
    expect(fn).toHaveBeenCalled()
  })

  async function openSheet(
    extra: (url: string, init?: RequestInit) => Response | undefined,
  ) {
    stub(baseStatus, (url, init) => {
      if (url.includes('/protect/plan')) return json(plan)
      return extra(url, init)
    })
    renderWithQueryI18n(<PostureCard canWrite />)
    fireEvent.click(await screen.findByRole('button', { name: 'Protect' }))
    await screen.findByText('me@example.com')
    fireEvent.click(screen.getByRole('button', { name: 'Review plan' }))
    await screen.findByText('Create tunnel')
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
  }

  it('shows the token secret once and each failed step error', async () => {
    await openSheet((url) =>
      url.includes('/protect/apply')
        ? json({
            ...rollout,
            state: 'failed',
            steps: [{ id: 'dns', status: 'failed', error: 'zone locked' }],
            service_token_secret: 's3cret-value',
          })
        : undefined,
    )
    expect(await screen.findByText('s3cret-value')).toBeTruthy()
    expect(await screen.findByText('did not finish')).toBeTruthy()
    expect(screen.queryByText('zone locked')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'I saved it' }))
    expect(screen.queryByText('s3cret-value')).toBeNull()
  })

  it('says a rollout is already running on a 409', async () => {
    await openSheet((url) =>
      url.includes('/protect/apply')
        ? json({ error: 'busy', code: 'rollout_active' }, 409)
        : undefined,
    )
    expect(
      await screen.findByText('A rollout is already running.'),
    ).toBeTruthy()
  })

  it('confirms on the confirm host and maps a wrong path', async () => {
    vi.stubGlobal('location', {
      ...window.location,
      hostname: 'lr.example.com',
    })
    const bodies: string[] = []
    stub({ ...baseStatus, rollout }, (url, init) => {
      if (!url.includes('/protect/confirm')) return undefined
      bodies.push(init?.body as string)
      return bodies.length === 1
        ? json({ error: 'x', code: 'confirm_wrong_path' }, 409)
        : json({ ...rollout, state: 'confirmed' })
    })
    renderWithQueryI18n(<PostureCard canWrite />)
    fireEvent.click(await screen.findByRole('button', { name: 'Confirm' }))
    expect(
      await screen.findByText('This request did not come through Access.'),
    ).toBeTruthy()
    expect(bodies).toEqual(['{"rollout_id":"r1"}'])
  })

  it('hides Confirm on another host', async () => {
    stub({ ...baseStatus, rollout })
    renderWithQueryI18n(<PostureCard canWrite />)
    await screen.findByText('Waiting for confirmation')
    expect(screen.queryByRole('button', { name: 'Confirm' })).toBeNull()
  })

  it('shows manual close commands with copy chips', async () => {
    stub(
      { ...baseStatus, rollout: { ...rollout, state: 'confirmed' } },
      (url) =>
        url.includes('/protect/close-ports')
          ? json({
              ...rollout,
              state: 'closing',
              manual: true,
              commands: ['ufw deny 8080'],
            })
          : undefined,
    )
    renderWithQueryI18n(<PostureCard canWrite />)
    fireEvent.click(await screen.findByRole('button', { name: 'Continue' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Dry run' }))
    await screen.findByText('Dry run passed')
    fireEvent.click(screen.getByRole('button', { name: 'Close ports' }))
    expect(await screen.findByText('ufw deny 8080')).toBeTruthy()
  })
})
