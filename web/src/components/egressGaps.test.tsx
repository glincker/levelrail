import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { parseEgressPorts } from '../lib/egressRules'
import { AppEgressPolicyCard } from './AppEgressPolicyCard'
import { AppEgressReportCard } from './AppEgressReportCard'
import { CommitSigningCard } from './CommitSigningCard'
import { SharedEnvSecretsCard } from './SharedEnvSecretsCard'
import { SharedSecretRotation } from './env/SharedSecretRotation'

vi.mock('../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))

vi.mock('../hooks/useBrand', () => ({
  useBrand: () => ({ DocsURL: 'https://docs.test' }),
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

describe('open egress policy form', () => {
  it('picks up a rule added from the report without losing edits', async () => {
    const stored = { host: 'a.test', port: 443 }
    let allow = [stored]
    const mock = vi.fn(
      (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
        const url = urlOf(input)
        if (init?.method === 'PUT') {
          allow = (JSON.parse(init.body as string) as { allow: typeof allow })
            .allow
        }
        const body: unknown = url.endsWith('/egress-report')
          ? {
              app: 'web',
              enabled: true,
              privacy: 'names_only',
              retention_hours: 0,
              mode: 'allowlist',
              names: [
                {
                  name: 'bad.test',
                  count: 1,
                  first_seen: '2026-12-01T10:00:00Z',
                  last_seen: '2026-12-01T11:00:00Z',
                  would_deny: true,
                },
              ],
            }
          : url.endsWith('/egress-policy')
            ? { app_name: 'web', mode: 'allowlist', allow }
            : []
        return Promise.resolve({
          ok: true,
          status: 200,
          json: () => Promise.resolve(body),
        } as unknown as Response)
      },
    )
    vi.stubGlobal('fetch', mock)
    renderWithQueryI18n(
      <>
        <AppEgressPolicyCard appName="web" />
        <AppEgressReportCard appName="web" />
      </>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Edit rules' }),
    )
    const host = screen.getByRole('textbox', { name: 'Allowed host' })
    await userEvent.clear(host)
    await userEvent.type(host, 'edited.test')
    await userEvent.click(
      await screen.findByRole('button', {
        name: 'Add bad.test to the allowlist',
      }),
    )
    await waitFor(() => {
      expect(
        screen.getAllByRole('textbox', { name: 'Allowed host' }),
      ).toHaveLength(2)
    })
    await userEvent.click(
      screen.getByRole('button', { name: 'Save allowlist' }),
    )
    await waitFor(() => {
      expect(allow).toEqual([
        { host: 'edited.test', port: 443 },
        { host: 'bad.test', port: 443 },
      ])
    })
  })
})

describe('shared env in use', () => {
  it('lists the consumers and forces the delete only after confirming', async () => {
    const mock = stubFetch((url) => {
      if (url.endsWith('/env/usage')) {
        return [{ key: 'API_KEY', apps: ['web'], hidden_apps: 1 }]
      }
      return url.endsWith('/env/all')
        ? [{ key: 'API_KEY', value: '', secret: true }]
        : []
    })
    renderWithQueryI18n(<SharedEnvSecretsCard scope="project" id="p1" />)
    await screen.findByText('Used by web, 1 app you cannot see')
    await userEvent.click(
      screen.getByRole('button', { name: 'Remove API_KEY' }),
    )
    expect(mock.mock.calls.some(([, i]) => i?.method === 'DELETE')).toBe(false)
    const confirm = await screen.findByRole('button', { name: 'Remove anyway' })
    mock.mockImplementation(() =>
      Promise.resolve({ ok: true, status: 204 } as unknown as Response),
    )
    await userEvent.click(confirm)
    await waitFor(() => {
      const del = mock.mock.calls.find(([, i]) => i?.method === 'DELETE')
      expect(del && urlOf(del[0])).toBe(
        '/api/v1/projects/p1/env/secrets/API_KEY?force=true',
      )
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
