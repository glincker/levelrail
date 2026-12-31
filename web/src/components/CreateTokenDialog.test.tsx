import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CreateTokenDialog } from './CreateTokenDialog'
import accessEn from '../locales/en/access.json'
import settingsEn from '../locales/en/settings.json'
import connectSetupEn from '../locales/en/connectSetup.json'
import networksEn from '../locales/en/tokenNetworks.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['settings', 'tokenNetworks', 'connectSetup', 'access'],
  defaultNS: 'settings',
  resources: {
    en: {
      settings: settingsEn,
      tokenNetworks: networksEn,
      connectSetup: connectSetupEn,
      access: accessEn,
    },
  },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function renderDialog() {
  const qc = createTestQueryClient()
  return render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={testI18n}>
        <CreateTokenDialog />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

// CreateTokenDialog is the proof-of-concept for CreateFlowKit's step
// indicator: step 1 is the details form, step 2 is the one-time secret
// reveal (TokenCreatedView), rendered by two different components that
// both read from the same CreateFlowSteps list.
describe('CreateTokenDialog', () => {
  it('walks step 1 (details) into step 2 (reveal) on success', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: true,
          status: 201,
          json: () =>
            Promise.resolve({
              id: 't1',
              name: 'ci-deploy',
              token: 'levelrail_sk_abc123',
              abilities: ['read'],
            }),
        } as unknown as Response),
      ),
    )
    const user = userEvent.setup()
    // user-event's own setup() installs a clipboard stub for keyboard
    // copy/paste simulation, overwriting whatever is defined before it;
    // ours has to come after to actually take effect.
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    })
    renderDialog()

    await user.click(screen.getByRole('button', { name: 'Create token' }))
    expect(screen.getByLabelText('Step 1 of 2: Details')).toBeInTheDocument()

    await user.type(screen.getByLabelText('Name'), 'ci-deploy')
    // Read only is preselected and nothing else is offered until opted in.
    expect(screen.getByRole('radio', { name: /Read only/ })).toBeChecked()
    expect(screen.queryAllByRole('checkbox')).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: 'Advanced' }))
    expect(
      screen.getByRole('switch', { name: 'Allow changes' }),
    ).not.toBeChecked()

    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'Create token',
      }),
    )

    await waitFor(() => {
      expect(
        screen.getByLabelText('Step 2 of 2: Save your token'),
      ).toBeInTheDocument()
    })
    expect(screen.getByText('Token created')).toBeInTheDocument()
    expect(screen.getByText('levelrail_sk_abc123')).toBeInTheDocument()

    // The sample command below has its own copy button, so use the token's row.
    const tokenRow = screen
      .getByText('levelrail_sk_abc123')
      .closest('pre')?.parentElement
    if (!tokenRow) throw new Error('token row not found')
    await user.click(within(tokenRow).getByRole('button', { name: /copy/i }))
    expect(writeText).toHaveBeenCalledWith('levelrail_sk_abc123')

    await user.click(screen.getByRole('button', { name: 'Done' }))
    await waitFor(() => {
      expect(screen.queryByText('Token created')).not.toBeInTheDocument()
    })
  })

  it('mints a sign-in approver token from the dedicated checkbox alone', async () => {
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          bodies.push(typeof init.body === 'string' ? init.body : '{}')
        }
        return Promise.resolve({
          ok: true,
          status: 201,
          json: () =>
            Promise.resolve({
              id: 't2',
              name: 'approver',
              token: 'tok',
              abilities: ['read'],
            }),
        } as unknown as Response)
      }),
    )
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: 'Create token' }))
    await user.type(screen.getByLabelText('Name'), 'approver')
    await user.click(screen.getByRole('button', { name: 'Advanced' }))
    await user.click(screen.getByRole('switch', { name: 'Allow changes' }))
    await user.click(screen.getAllByRole('checkbox')[0]!)
    await user.click(screen.getAllByRole('checkbox')[2]!)
    await user.click(
      screen.getByRole('checkbox', { name: /Approve my sign-ins/ }),
    )
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'Create token',
      }),
    )
    await waitFor(() => {
      expect(bodies.length).toBe(1)
    })
    const body = JSON.parse(bodies[0] ?? '{}') as {
      abilities: string[]
      expires_in_days?: number
    }
    expect(body.abilities).toEqual(['signin:approve'])
    expect(body.expires_in_days).toBe(30)
  })

  it('refuses a sign-in approver token for an agent', async () => {
    const fetchMock = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: 'Create token' }))
    await user.type(screen.getByLabelText('Name'), 'approver')
    await user.click(screen.getByRole('button', { name: 'Advanced' }))
    await user.type(screen.getByLabelText('Agent name (optional)'), 'bot')
    await user.click(screen.getByRole('switch', { name: 'Allow changes' }))
    await user.click(screen.getAllByRole('checkbox')[0]!)
    await user.click(screen.getAllByRole('checkbox')[2]!)
    await user.click(
      screen.getByRole('checkbox', { name: /Approve my sign-ins/ }),
    )
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'Create token',
      }),
    )
    expect(
      await screen.findByText(
        'A token that approves sign-ins cannot be issued to an agent',
      ),
    ).toBeInTheDocument()
    const posts = fetchMock.mock.calls.filter(
      (call) => call[1]?.method === 'POST',
    )
    expect(posts).toHaveLength(0)
  })
  it('creates a read-only token by default', async () => {
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') bodies.push(init.body as string)
        return Promise.resolve({
          ok: true,
          status: 201,
          json: () =>
            Promise.resolve({
              id: 't3',
              name: 'mcp',
              token: 'tok',
              abilities: ['read'],
            }),
        } as unknown as Response)
      }),
    )
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: 'Create token' }))
    await user.type(screen.getByLabelText('Name'), 'mcp')
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'Create token',
      }),
    )
    await waitFor(() => {
      expect(bodies.length).toBe(1)
    })
    const body = JSON.parse(bodies[0] ?? '{}') as { abilities: string[] }
    expect(body.abilities).toEqual(['read'])
  })
  it('submits the preselected Read only preset as is with 90 day expiry', async () => {
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') bodies.push(init.body as string)
        return Promise.resolve({
          ok: true,
          status: 201,
          json: () =>
            Promise.resolve({
              id: 't5',
              name: 'x',
              token: 'tok',
              abilities: ['read'],
            }),
        } as unknown as Response)
      }),
    )
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: 'Create token' }))
    await user.type(screen.getByLabelText('Name'), 'x')
    expect(screen.getByRole('radio', { name: /Read only/ })).toBeChecked()
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'Create token',
      }),
    )
    await waitFor(() => {
      expect(bodies.length).toBe(1)
    })
    const body = JSON.parse(bodies[0] ?? '{}') as {
      abilities: string[]
      expires_in_days?: number
      no_expiry?: boolean
    }
    expect(body.abilities).toEqual(['read'])
    expect(body.expires_in_days).toBe(90)
    expect(body.no_expiry).toBeUndefined()
  })

  it('sends the allowed networks as a clean list', async () => {
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') bodies.push(init.body as string)
        return Promise.resolve({
          ok: true,
          status: 201,
          json: () =>
            Promise.resolve({
              id: 't4',
              name: 'ci',
              token: 'tok',
              abilities: ['read'],
            }),
        } as unknown as Response)
      }),
    )
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: 'Create token' }))
    await user.type(screen.getByLabelText('Name'), 'ci')
    await user.click(screen.getByRole('button', { name: 'Advanced' }))
    await user.type(
      screen.getByLabelText('Allowed networks'),
      '203.0.113.0/24, 2001:db8::/32 203.0.113.0/24',
    )
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'Create token',
      }),
    )
    await waitFor(() => {
      expect(bodies.length).toBe(1)
    })
    const body = JSON.parse(bodies[0] ?? '{}') as { allowed_networks: string[] }
    expect(body.allowed_networks).toEqual(['203.0.113.0/24', '2001:db8::/32'])
  })

  it('refuses a malformed network before any request', async () => {
    const fetchMock = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: 'Create token' }))
    await user.type(screen.getByLabelText('Name'), 'ci')
    await user.click(screen.getByRole('button', { name: 'Advanced' }))
    await user.type(screen.getByLabelText('Allowed networks'), '10.0.0.1/40')
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'Create token',
      }),
    )
    expect(
      await screen.findByText('Not a valid address or CIDR: 10.0.0.1/40'),
    ).toBeInTheDocument()
    expect(
      fetchMock.mock.calls.filter((c) => c[1]?.method === 'POST'),
    ).toHaveLength(0)
  })
})
