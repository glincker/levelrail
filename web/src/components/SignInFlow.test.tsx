import { QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => vi.fn(),
    useRouter: () => ({ invalidate: vi.fn() }),
    Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
  }
})

import i18n from '@/i18n'
import { SignInFlow } from './SignInFlow'
import { signInKeys } from '../queries/signIn'
import { createTestQueryClient } from '@/test/testQueryClient'

function mockFetch(handler: (url: string) => Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : String(input)
      return Promise.resolve(handler(url))
    }),
  )
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function renderFlow(username: string, passkeys = true) {
  const client = createTestQueryClient()
  client.setQueryData(signInKeys.options, {
    code_login: false,
    trusted_device_days: 0,
    email_configured: false,
    passkeys,
  })
  return render(
    <QueryClientProvider client={client}>
      <SignInFlow username={username} onUsernameChange={vi.fn()} />
    </QueryClientProvider>,
  )
}

describe('SignInFlow', () => {
  const originalCredential = window.PublicKeyCredential

  // Preloaded so the lazy namespaces never suspend a render that has no boundary.
  beforeAll(async () => {
    await i18n.loadNamespaces(['signIn', 'passkeys'])
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    window.PublicKeyCredential = originalCredential
    delete window.__LEVELRAIL_DESKTOP__
  })

  it('offers a passkey prompt when the account has one registered', async () => {
    // jsdom has no WebAuthn implementation; stub presence to simulate a supporting browser.
    // @ts-expect-error minimal stub, only presence is checked
    window.PublicKeyCredential = class {}
    const user = userEvent.setup()
    mockFetch((url) =>
      url.includes('/passkey-login/begin')
        ? json({
            session_id: 'sess-1',
            options: { publicKey: { challenge: 'abc', rpId: 'localhost' } },
          })
        : json({}, 404),
    )
    renderFlow('alice')
    await user.click(screen.getByRole('button', { name: 'Continue' }))
    expect(
      await screen.findByRole('button', { name: 'Sign in as alice' }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Use your password instead' }),
    ).toBeInTheDocument()
  })

  it.each([
    ['the server has no passkeys', false, false],
    ['it runs in the Mac app window', true, true],
  ])('hides passkey sign-in when %s', (_name, configured, desktop) => {
    // @ts-expect-error minimal stub, only presence is checked
    window.PublicKeyCredential = class {}
    window.__LEVELRAIL_DESKTOP__ = desktop
    renderFlow('', configured)
    expect(
      screen.queryByRole('button', { name: 'passkey.discoverable' }),
    ).not.toBeInTheDocument()
    expect(screen.getByLabelText('Username')).toHaveAttribute(
      'autocomplete',
      'username',
    )
  })

  it('starts usernameless sign-in without a username', async () => {
    // @ts-expect-error minimal stub, only presence is checked
    window.PublicKeyCredential = class {}
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : String(input)
        if (url.includes('/passkey-login/begin')) {
          bodies.push(typeof init?.body === 'string' ? init.body : '')
          return Promise.resolve(json({ error: 'refused' }, 401))
        }
        return Promise.resolve(json({}, 404))
      }),
    )
    const user = userEvent.setup()
    renderFlow('')
    await user.click(
      screen.getByRole('button', { name: 'Sign in with a passkey' }),
    )
    await waitFor(() => {
      expect(bodies).toEqual(['{"discoverable":true}'])
    })
  })

  it('falls back to a password field when the account has no passkey', async () => {
    // @ts-expect-error minimal stub, only presence is checked
    window.PublicKeyCredential = class {}
    const user = userEvent.setup()
    mockFetch((url) =>
      url.includes('/passkey-login/begin')
        ? json({ error: 'no passkey available for this account' }, 401)
        : json({}, 404),
    )
    renderFlow('bob')
    await user.click(screen.getByRole('button', { name: 'Continue' }))
    await waitFor(() => {
      expect(screen.getByLabelText('Password')).toBeInTheDocument()
    })
    expect(screen.getByText(/Signing in as/)).toHaveTextContent('bob')
    expect(screen.queryByLabelText('Username')).not.toBeInTheDocument()
  })

  it.each([
    ['passkeys are not configured on this server', 501],
    ['the server errored', 500],
    ['the request was rate limited', 429],
  ])('still offers the password when %s', async (_name, status) => {
    // @ts-expect-error minimal stub, only presence is checked
    window.PublicKeyCredential = class {}
    const user = userEvent.setup()
    mockFetch((url) =>
      url.includes('/passkey-login/begin')
        ? json(
            {
              error:
                'passkeys are not available: set the dashboard URL or the WebAuthn relying party override',
            },
            status,
          )
        : json({}, 404),
    )
    renderFlow('gdsks')
    await user.click(screen.getByRole('button', { name: 'Continue' }))
    await waitFor(() => {
      expect(screen.getByLabelText('Password')).toBeInTheDocument()
    })
    expect(
      screen.queryByText(/passkeys are not available/),
    ).not.toBeInTheDocument()
  })

  it('does not call the passkey endpoint when the browser has no WebAuthn support', async () => {
    // jsdom has no WebAuthn implementation by default, this is the real baseline.
    delete (window as { PublicKeyCredential?: unknown }).PublicKeyCredential
    const urls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        urls.push(url)
        return Promise.resolve(json({}, 404))
      }),
    )
    const user = userEvent.setup()
    renderFlow('carol')
    await user.click(screen.getByRole('button', { name: 'Continue' }))
    await waitFor(() => {
      expect(screen.getByLabelText('Password')).toBeInTheDocument()
    })
    expect(urls.filter((u) => u.includes('passkey'))).toHaveLength(0)
  })

  it('marks the username input for password managers and passkey autofill', () => {
    // @ts-expect-error minimal stub, only presence is checked
    window.PublicKeyCredential = class {}
    renderFlow('')
    const input = screen.getByLabelText('Username')
    expect(input).toHaveAttribute('name', 'username')
    expect(input).toHaveAttribute('autocomplete', 'username webauthn')
    expect(input).toHaveAttribute('spellcheck', 'false')
    expect(input).toHaveAttribute('autocapitalize', 'none')
    expect(screen.getByRole('button', { name: 'Continue' })).toHaveAttribute(
      'type',
      'submit',
    )
  })

  it('continues on Enter through native form submit', async () => {
    delete (window as { PublicKeyCredential?: unknown }).PublicKeyCredential
    const user = userEvent.setup()
    renderFlow('dave')
    await user.type(screen.getByLabelText('Username'), '{Enter}')
    await waitFor(() => {
      expect(screen.getByLabelText('Password')).toBeInTheDocument()
    })
  })

  it('does not continue on the Enter keydown that confirms an IME composition', () => {
    delete (window as { PublicKeyCredential?: unknown }).PublicKeyCredential
    renderFlow('erin')
    const input = screen.getByLabelText('Username')
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true })
    fireEvent.keyDown(input, { key: 'Enter', keyCode: 229 })
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument()
    expect(screen.getByLabelText('Username')).toBeInTheDocument()
  })
})
