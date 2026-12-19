import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Wrap } from './onboardingTestKit'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('../getStarted/FirstAppStatus', () => ({
  FirstAppStatus: () => <p>status</p>,
}))

import { FirstAppSteps } from './FirstAppSteps'

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

function stubFetch(createStatus: number, gitFail = false) {
  const calls: { url: string; body: string }[] = []
  let created = false
  const fn = vi.fn((url: string, init?: RequestInit) => {
    calls.push({ url, body: typeof init?.body === 'string' ? init.body : '' })
    if (url === '/api/v1/apps' && init?.method === 'POST') {
      created = createStatus === 201
      return Promise.resolve(
        createStatus === 201
          ? json({ name: 'web', domains: [] }, 201)
          : json({ error: 'name taken' }, createStatus),
      )
    }
    if (gitFail && url.includes('/git-source')) {
      return Promise.resolve(json({ error: 'repo not reachable' }, 400))
    }
    if (url.startsWith('/api/v1/setup/access')) {
      return Promise.resolve(
        json({ current: { apps_base_domain: 'apps.example.com' } }),
      )
    }
    if (url.startsWith('/api/v1/apps') && created) {
      return Promise.resolve(
        json([{ name: 'nginx', status: { variant: 'success' }, domains: [] }]),
      )
    }
    return Promise.resolve(json([]))
  })
  vi.stubGlobal('fetch', fn)
  return calls
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('FirstAppSteps', () => {
  it('walks source, domain, deploy and creates the app with the generated host', async () => {
    const calls = stubFetch(201)
    render(
      <Wrap>
        <FirstAppSteps />
      </Wrap>,
    )
    fireEvent.click(await screen.findByRole('radio', { name: 'Docker image' }))
    fireEvent.change(screen.getByLabelText('Image'), {
      target: { value: 'nginx:alpine' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    await waitFor(() => {
      expect(screen.getByLabelText('Domain (optional)')).toHaveValue(
        'nginx.apps.example.com',
      )
    })
    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    fireEvent.click(screen.getByRole('button', { name: 'Deploy' }))
    await waitFor(() => {
      const create = calls.find((c) => c.url === '/api/v1/apps' && c.body)
      expect(JSON.parse(create?.body ?? '{}')).toMatchObject({
        name: 'nginx',
        image: 'nginx:alpine',
        domains: ['nginx.apps.example.com'],
      })
    })
    expect(await screen.findByText('status')).toBeInTheDocument()
  })

  it('shows the failure cause and offers a retry', async () => {
    stubFetch(409)
    render(
      <Wrap>
        <FirstAppSteps />
      </Wrap>,
    )
    fireEvent.click(await screen.findByRole('radio', { name: 'Docker image' }))
    fireEvent.change(screen.getByLabelText('Image'), {
      target: { value: 'nginx' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    fireEvent.click(screen.getByRole('button', { name: 'Deploy' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('name taken')
    expect(screen.getByRole('button', { name: 'Try again' })).toBeEnabled()
  })

  it('creates once on a double click', async () => {
    const calls = stubFetch(201)
    render(
      <Wrap>
        <FirstAppSteps />
      </Wrap>,
    )
    fireEvent.click(await screen.findByRole('radio', { name: 'Docker image' }))
    fireEvent.change(screen.getByLabelText('Image'), {
      target: { value: 'nginx' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    const deploy = screen.getByRole('button', { name: 'Deploy' })
    fireEvent.click(deploy)
    fireEvent.click(deploy)
    await screen.findByText('status')
    expect(
      calls.filter((c) => c.url === '/api/v1/apps' && c.body),
    ).toHaveLength(1)
  })

  async function gitFlow() {
    fireEvent.click(await screen.findByRole('radio', { name: 'Git repo' }))
    fireEvent.change(screen.getByLabelText('Public repo URL'), {
      target: { value: 'https://github.com/org/web' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    fireEvent.click(screen.getByRole('button', { name: 'Deploy' }))
  }

  it('stops before the build on a git connect failure and retry does not create again', async () => {
    const calls = stubFetch(201, true)
    render(
      <Wrap>
        <FirstAppSteps />
      </Wrap>,
    )
    await gitFlow()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'repo not reachable',
    )
    expect(calls.some((c) => c.url.includes('/builds'))).toBe(false)
    fireEvent.click(await screen.findByRole('button', { name: 'Try again' }))
    await screen.findByRole('alert')
    expect(
      calls.filter((c) => c.url === '/api/v1/apps' && c.body),
    ).toHaveLength(1)
  })
})

describe('FirstAppSteps gating', () => {
  it('is hidden by CanvasOfferCard for a read-only user', async () => {
    vi.resetModules()
    vi.doMock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => false }))
    vi.doMock('../../hooks/useViewMode', () => ({
      useShellMode: () => ({
        mode: 'canvas',
        setMode: vi.fn(),
        available: true,
        accountLoaded: true,
        accountShell: 'canvas',
      }),
    }))
    stubFetch(201)
    const { CanvasOfferCard } = await import('../canvasShell/CanvasOfferCard')
    render(
      <Wrap>
        <CanvasOfferCard />
      </Wrap>,
    )
    expect(screen.queryByRole('list')).toBeNull()
    vi.doUnmock('../../hooks/useCanDeploy')
    vi.doUnmock('../../hooks/useViewMode')
  })
})
