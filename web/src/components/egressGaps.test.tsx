import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { parseEgressPorts } from '../lib/egressRules'
import { AppEgressReportCard } from './AppEgressReportCard'
import { CommitSigningCard } from './CommitSigningCard'
import { SharedSecretRotation } from './env/SharedSecretRotation'

vi.mock('../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))

type Handler = (url: string) => unknown

function urlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input
  return input instanceof URL ? input.toString() : input.url
}

function stubFetch(handler: Handler) {
  const mock = vi.fn<
    (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
  >((input) => {
    const url = urlOf(input)
    return Promise.resolve({
      ok: true,
      status: 200,
      json: () => Promise.resolve(handler(url)),
    } as unknown as Response)
  })
  vi.stubGlobal('fetch', mock)
  return mock
}

function sentBody(mock: ReturnType<typeof stubFetch>, method: string) {
  const call = mock.mock.calls.find(([, init]) => init?.method === method)
  if (!call) return undefined
  const body: unknown = JSON.parse(call[1]?.body as string)
  return { url: urlOf(call[0]), body }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('parseEgressPorts', () => {
  it('accepts a port or an ordered range', () => {
    expect(parseEgressPorts('443')).toEqual({ port: 443 })
    expect(parseEgressPorts(' 8000-8100 ')).toEqual({
      port: 8000,
      port_end: 8100,
    })
    for (const bad of ['', '0', '70000', '90-80', '1-70000', 'abc']) {
      expect(parseEgressPorts(bad)).toBeNull()
    }
  })
})

describe('AppEgressReportCard', () => {
  it('appends a denied name to the stored allowlist', async () => {
    const stored = { host: 'a.test', port: 8000, port_end: 8100 }
    const mock = stubFetch((url) => {
      if (url.endsWith('/egress-report')) {
        return {
          app: 'web',
          enabled: true,
          privacy: 'names_only',
          retention_hours: 0,
          mode: 'allowlist',
          names: [
            {
              name: 'bad.test',
              count: 3,
              first_seen: '2026-12-01T10:00:00Z',
              last_seen: '2026-12-01T11:00:00Z',
              would_deny: true,
            },
          ],
        }
      }
      return { app_name: 'web', mode: 'allowlist', allow: [stored] }
    })
    renderWithQueryI18n(<AppEgressReportCard appName="web" />)
    await userEvent.click(
      await screen.findByRole('button', {
        name: 'Add bad.test to the allowlist',
      }),
    )
    await waitFor(() => {
      expect(sentBody(mock, 'PUT')?.body).toEqual({
        mode: 'allowlist',
        allow: [stored, { host: 'bad.test', port: 443 }],
      })
    })
  })
})

describe('SharedSecretRotation', () => {
  it('rotates with a generated value', async () => {
    const mock = stubFetch((url) =>
      url.endsWith('/secret-rotation')
        ? []
        : {
            key: 'DB_PASS',
            interval_days: 90,
            grace_hours: 0,
            status: 'ok',
            state: 'idle',
          },
    )
    renderWithQueryI18n(
      <SharedSecretRotation scope="project" id="p1" secretKey="DB_PASS" />,
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Rotate DB_PASS' }),
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Generate and rotate' }),
    )
    await waitFor(() => {
      expect(sentBody(mock, 'POST')).toEqual({
        url: '/api/v1/projects/p1/env/secrets/DB_PASS/rotate',
        body: {},
      })
    })
    expect(await screen.findByText(/Every 90 days/)).toBeInTheDocument()
  })
})

describe('CommitSigningCard', () => {
  it('needs a key before it saves a required policy', async () => {
    const mock = stubFetch((url) =>
      url.endsWith('/commit-signing')
        ? { required: false, allowed_keys: [] }
        : { repo_url: 'https://git.test/r.git', branch: 'main' },
    )
    renderWithQueryI18n(<CommitSigningCard appName="web" />)
    await userEvent.click(
      await screen.findByRole('switch', { name: 'Require signed commits' }),
    )
    const save = screen.getByRole('button', { name: 'Save signing policy' })
    expect(save).toBeDisabled()
    await userEvent.type(
      screen.getByLabelText('Allowed SSH public keys'),
      'ssh-ed25519 AAAA test',
    )
    await userEvent.click(save)
    await waitFor(() => {
      expect(sentBody(mock, 'PUT')?.body).toEqual({
        required: true,
        allowed_keys: ['ssh-ed25519 AAAA test'],
      })
    })
  })
})
