import { describe, expect, it, vi, afterEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import SecretProvidersSection from './SecretProvidersSection'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SecretProvidersSection', () => {
  it('lists providers and never shows a token value', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              providers: [
                {
                  name: 'prod',
                  type: 'doppler',
                  project: 'api',
                  environment: 'prd',
                  self_hosted: false,
                  has_token: true,
                  updated_at: '2026-11-07T00:00:00Z',
                },
              ],
            }),
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretProvidersSection />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('prod')).toBeTruthy()
    expect(screen.getByText('api / prd', { exact: false })).toBeTruthy()
  })

  it('requires the Connect URL for 1Password and sends no environment', async () => {
    const calls: { url: string; init?: RequestInit }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push({ url, init })
        if (init?.method === 'PUT') return Promise.resolve(new Response('{}'))
        return Promise.resolve(
          new Response(
            JSON.stringify({
              providers: [
                {
                  name: 'vaults',
                  type: 'onepassword',
                  project: 'Prod',
                  environment: '',
                  self_hosted: true,
                  has_token: true,
                  updated_at: '2026-11-07T00:00:00Z',
                },
              ],
            }),
          ),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretProvidersSection />
      </QueryClientProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'secretProviders.edit' }),
    )
    expect(screen.queryByLabelText('secretProviders.envDoppler')).toBeNull()
    await userEvent.click(
      screen.getByRole('button', { name: 'secretProviders.save' }),
    )
    expect((await screen.findByRole('alert')).textContent).toContain(
      'secretProviders.errBaseUrl',
    )
    fireEvent.change(screen.getByLabelText('secretProviders.baseUrlConnect'), {
      target: { value: 'https://connect.internal:8080' },
    })
    await userEvent.click(
      screen.getByRole('button', { name: 'secretProviders.save' }),
    )
    await waitFor(() => {
      expect(calls.some((c) => c.init?.method === 'PUT')).toBe(true)
    })
    const put = calls.find((c) => c.init?.method === 'PUT')
    const body = JSON.parse(put?.init?.body as string) as Record<
      string,
      unknown
    >
    expect(body).toMatchObject({
      type: 'onepassword',
      project: 'Prod',
      base_url: 'https://connect.internal:8080',
    })
    expect(body).not.toHaveProperty('environment')
  })

  it('blocks Save for 1Password when the vault is empty', async () => {
    const methods: (string | undefined)[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        methods.push(init?.method)
        return Promise.resolve(
          new Response(
            JSON.stringify({
              providers: [
                {
                  name: 'vaults',
                  type: 'onepassword',
                  project: '',
                  environment: '',
                  base_url: 'https://connect.internal:8080',
                  has_token: true,
                  updated_at: '2026-11-07T00:00:00Z',
                },
              ],
            }),
          ),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretProvidersSection />
      </QueryClientProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'secretProviders.edit' }),
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'secretProviders.save' }),
    )
    expect((await screen.findByRole('alert')).textContent).toContain(
      'secretProviders.errVault',
    )
    expect(methods).not.toContain('PUT')
  })

  it('shows the Connect server origin and vault for 1Password rows', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              providers: [
                {
                  name: 'op1',
                  type: 'onepassword',
                  project: 'Infra',
                  base_url: 'https://user:pw@connect.internal:8080/x?k=v',
                  self_hosted: true,
                  has_token: true,
                  updated_at: '2026-11-07T00:00:00Z',
                },
              ],
            }),
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretProvidersSection />
      </QueryClientProvider>,
    )
    expect(
      await screen.findByText('https://connect.internal:8080 / Infra', {
        exact: false,
      }),
    ).toBeTruthy()
    expect(screen.queryByText('pw', { exact: false })).toBeNull()
  })

  it('Add provider Save sends one PUT with the typed token and never echoes it', async () => {
    window.HTMLElement.prototype.hasPointerCapture = () => false
    window.HTMLElement.prototype.scrollIntoView = () => undefined
    const calls: { url: string; init?: RequestInit }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push({ url, init })
        if (init?.method === 'PUT') {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                name: 'op1',
                type: 'onepassword',
                project: 'Prod',
                self_hosted: true,
                has_token: true,
                updated_at: '2026-11-08T00:00:00Z',
              }),
            ),
          )
        }
        return Promise.resolve(new Response(JSON.stringify({ providers: [] })))
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretProvidersSection />
      </QueryClientProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'secretProviders.add' }),
    )
    await userEvent.type(screen.getByLabelText('secretProviders.name'), 'op1')
    await userEvent.click(screen.getByLabelText('secretProviders.type'))
    await userEvent.click(
      await screen.findByRole('option', { name: '1Password' }),
    )
    await userEvent.type(
      screen.getByLabelText('secretProviders.projectOnePassword'),
      'Prod',
    )
    await userEvent.type(
      screen.getByLabelText('secretProviders.baseUrlConnect'),
      'https://connect.internal:8080',
    )
    await userEvent.type(
      screen.getByLabelText('secretProviders.token'),
      'tok-123',
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'secretProviders.save' }),
    )
    await waitFor(() => {
      expect(calls.filter((c) => c.init?.method === 'PUT')).toHaveLength(1)
    })
    const put = calls.find((c) => c.init?.method === 'PUT')
    expect(put?.url).toContain('/op1')
    expect(JSON.parse(put?.init?.body as string)).toMatchObject({
      type: 'onepassword',
      project: 'Prod',
      token: 'tok-123',
    })
    await waitFor(() => {
      expect(screen.queryByRole('form')).toBeNull()
    })
    expect(document.body.textContent).not.toContain('tok-123')
  })

  it('maps the Infisical client ID and secret to the prefixed credential', async () => {
    window.HTMLElement.prototype.hasPointerCapture = () => false
    window.HTMLElement.prototype.scrollIntoView = () => undefined
    const calls: { url: string; init?: RequestInit }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push({ url, init })
        if (init?.method === 'PUT') return Promise.resolve(new Response('{}'))
        return Promise.resolve(new Response(JSON.stringify({ providers: [] })))
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretProvidersSection />
      </QueryClientProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'secretProviders.add' }),
    )
    await userEvent.type(screen.getByLabelText('secretProviders.name'), 'inf')
    await userEvent.click(screen.getByLabelText('secretProviders.type'))
    await userEvent.click(
      await screen.findByRole('option', { name: '1Password' }),
    )
    fireEvent.change(screen.getByLabelText('secretProviders.baseUrlConnect'), {
      target: { value: 'https://connect.internal:8080' },
    })
    await userEvent.type(screen.getByLabelText('secretProviders.token'), 'tok')
    await userEvent.click(screen.getByLabelText('secretProviders.type'))
    await userEvent.click(
      await screen.findByRole('option', { name: 'Infisical' }),
    )
    await userEvent.type(
      screen.getByLabelText('secretProviders.projectInfisical'),
      'ws1',
    )
    await userEvent.type(
      screen.getByLabelText('secretProviders.envInfisical'),
      'prod',
    )
    await userEvent.clear(
      screen.getByLabelText('secretProviders.tokenOrIdentity'),
    )
    await userEvent.type(
      screen.getByLabelText('secretProviders.clientId'),
      'cid',
    )
    await userEvent.type(
      screen.getByLabelText('secretProviders.clientSecret'),
      'shh',
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'secretProviders.save' }),
    )
    await waitFor(() => {
      expect(calls.some((c) => c.init?.method === 'PUT')).toBe(true)
    })
    const put = calls.find((c) => c.init?.method === 'PUT')
    expect(JSON.parse(put?.init?.body as string)).toMatchObject({
      type: 'infisical',
      token: 'infisical-identity:cid:shh',
    })
    await waitFor(() => {
      expect(screen.queryByRole('form')).toBeNull()
    })
    expect(document.body.textContent).not.toContain('shh')
  })

  function stubEditable(row: Record<string, unknown>) {
    const calls: { url: string; init?: RequestInit }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push({ url, init })
        if (init?.method === 'PUT') return Promise.resolve(new Response('{}'))
        return Promise.resolve(
          new Response(JSON.stringify({ providers: [row] })),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretProvidersSection />
      </QueryClientProvider>,
    )
    return calls
  }

  const infisicalRow = {
    name: 'inf',
    type: 'infisical',
    project: 'ws1',
    environment: 'prod',
    client_id: 'cid-stored',
    self_hosted: false,
    has_token: true,
    updated_at: '2026-11-08T00:00:00Z',
  }

  it('prefills the Infisical client ID on edit and keeps the secret empty', async () => {
    const calls = stubEditable(infisicalRow)
    await userEvent.click(
      await screen.findByRole('button', { name: 'secretProviders.edit' }),
    )
    expect(
      screen.getByLabelText<HTMLInputElement>('secretProviders.clientId').value,
    ).toBe('cid-stored')
    expect(
      screen.getByLabelText<HTMLInputElement>('secretProviders.clientSecret')
        .value,
    ).toBe('')
    await userEvent.click(
      screen.getByRole('button', { name: 'secretProviders.save' }),
    )
    await waitFor(() => {
      expect(calls.some((c) => c.init?.method === 'PUT')).toBe(true)
    })
    const body = JSON.parse(
      calls.find((c) => c.init?.method === 'PUT')?.init?.body as string,
    ) as Record<string, unknown>
    expect(body.token).toBeUndefined()
  })

  it('requires the client secret only once the client ID changes', async () => {
    const calls = stubEditable(infisicalRow)
    await userEvent.click(
      await screen.findByRole('button', { name: 'secretProviders.edit' }),
    )
    await userEvent.type(screen.getByLabelText('secretProviders.clientId'), 'x')
    await userEvent.click(
      screen.getByRole('button', { name: 'secretProviders.save' }),
    )
    expect((await screen.findByRole('alert')).textContent).toContain(
      'secretProviders.errIdentityReenter',
    )
    expect(calls.some((c) => c.init?.method === 'PUT')).toBe(false)
    await userEvent.type(
      screen.getByLabelText('secretProviders.clientSecret'),
      'shh',
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'secretProviders.save' }),
    )
    await waitFor(() => {
      expect(calls.some((c) => c.init?.method === 'PUT')).toBe(true)
    })
    const body = JSON.parse(
      calls.find((c) => c.init?.method === 'PUT')?.init?.body as string,
    ) as Record<string, unknown>
    expect(body.token).toBe('infisical-identity:cid-storedx:shh')
  })

  it('blocks Save client-side when the 1Password vault is empty', async () => {
    const calls = stubEditable({
      name: 'vaults',
      type: 'onepassword',
      project: 'Prod',
      base_url: 'https://connect.internal:8080',
      self_hosted: true,
      has_token: true,
      updated_at: '2026-11-08T00:00:00Z',
    })
    await userEvent.click(
      await screen.findByRole('button', { name: 'secretProviders.edit' }),
    )
    await userEvent.clear(
      screen.getByLabelText('secretProviders.projectOnePassword'),
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'secretProviders.save' }),
    )
    expect((await screen.findByRole('alert')).textContent).toContain(
      'secretProviders.errVault',
    )
    expect(calls.some((c) => c.init?.method === 'PUT')).toBe(false)
  })
  describe('backend warnings', () => {
    const base = {
      name: 'onprem',
      type: 'infisical',
      project: 'ws',
      environment: 'prod',
      base_url: 'http://10.0.0.5',
      self_hosted: true,
      has_token: true,
      updated_at: '2026-11-08T00:00:00Z',
    }
    const plainHTTP = 'plain http to a private address'

    function stubProviders(
      provider: Record<string, unknown>,
      test: Record<string, unknown> = { ok: true },
    ) {
      vi.stubGlobal(
        'fetch',
        vi.fn((url: string) =>
          Promise.resolve(
            new Response(
              JSON.stringify(
                url.endsWith('/test') ? test : { providers: [provider] },
              ),
            ),
          ),
        ),
      )
      render(
        <QueryClientProvider client={new QueryClient()}>
          <SecretProvidersSection />
        </QueryClientProvider>,
      )
    }

    it('shows a provider row warning banner', async () => {
      stubProviders({ ...base, warnings: [plainHTTP] })
      expect(await screen.findByText(plainHTTP)).toBeTruthy()
      expect(screen.getByText('secretBackend.warningsTitle')).toBeTruthy()
    })

    it('shows no banner when the provider has no warnings', async () => {
      stubProviders({ ...base, warnings: [] })
      expect(await screen.findByText('onprem')).toBeTruthy()
      expect(screen.queryByText('secretBackend.warningsTitle')).toBeNull()
    })

    it('shows the test result warnings', async () => {
      stubProviders(base, { ok: true, warnings: [plainHTTP] })
      expect(screen.queryByText('secretBackend.warningsTitle')).toBeNull()
      await userEvent.click(
        await screen.findByRole('button', { name: 'secretProviders.test' }),
      )
      expect(await screen.findByText(plainHTTP)).toBeTruthy()
      expect(screen.getByText('secretProviders.testOk')).toBeTruthy()
    })

    it('shows no banner for a test result without warnings', async () => {
      stubProviders(base, { ok: true })
      await userEvent.click(
        await screen.findByRole('button', { name: 'secretProviders.test' }),
      )
      expect(await screen.findByText('secretProviders.testOk')).toBeTruthy()
      expect(screen.queryByText('secretBackend.warningsTitle')).toBeNull()
    })
  })

  it('saves a Google service account key without environment or base URL', async () => {
    const calls: RequestInit[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          calls.push(init)
          return Promise.resolve(new Response('{}'))
        }
        return Promise.resolve(
          new Response(
            JSON.stringify({
              providers: [
                {
                  name: 'gc',
                  type: 'gcp_secret_manager',
                  project: 'my-project',
                  environment: '',
                  self_hosted: false,
                  has_token: false,
                  updated_at: '2026-11-07T00:00:00Z',
                },
              ],
            }),
          ),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretProvidersSection />
      </QueryClientProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'secretProviders.edit' }),
    )
    expect(screen.queryByLabelText('secretProviders.envInfisical')).toBeNull()
    expect(screen.queryByLabelText('secretProviders.baseUrl')).toBeNull()
    fireEvent.change(screen.getByLabelText('secretProviders.gcpKey'), {
      target: { value: '{"client_email":"a","private_key":"b"}' },
    })
    await userEvent.click(
      screen.getByRole('button', { name: 'secretProviders.save' }),
    )
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(JSON.parse(calls[0]?.body as string)).toEqual({
      type: 'gcp_secret_manager',
      project: 'my-project',
      token: '{"client_email":"a","private_key":"b"}',
    })
  })
})
