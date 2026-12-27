import { QueryClientProvider } from '@tanstack/react-query'
import userEvent from '@testing-library/user-event'
import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Brand } from '../types/brand'
import { CommonI18n } from '../test/commonI18n'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import commonEn from '../locales/en/common.json'
import signInEn from '../locales/en/signIn.json'
import uiSharedEn from '../locales/en/uiShared.json'
import demoEn from '../locales/en/demo.json'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => vi.fn(),
    useRouter: () => ({}),
    Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
  }
})

vi.mock('../hooks/useBrand', () => ({ useBrand: vi.fn() }))

import { useBrand } from '../hooks/useBrand'
import { LoginScreen } from './LoginScreen'
import { ThemeProvider } from './ThemeProvider'
import { createTestQueryClient } from '@/test/testQueryClient'

const brand: Brand = {
  Name: 'Test Brand',
  ShortName: 'testbrand',
  BinaryName: 'testbin',
  Domain: 'test.example',
  SupportURL: '',
  PrimaryColor: '',
  LogoSVG: '',
  DocsURL: '',
  DiscussionsURL: '',
  RepoURL: '',
}

function mockFetch(needsSetup: boolean, installKind?: string) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : String(input)
      const body = url.endsWith('/api/v1/auth/setup-status')
        ? { needs_setup: needsSetup }
        : url.includes('/oauth/providers')
          ? []
          : { enabled: false, install_kind: installKind }
      return Promise.resolve(
        new Response(JSON.stringify(body), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    }),
  )
}

function findTitle(text: string) {
  return screen.findByRole('heading', { level: 1, name: text })
}

function renderScreen(setup?: string, sessionEnded = false) {
  const client = createTestQueryClient()
  return render(
    <QueryClientProvider client={client}>
      <CommonI18n>
        <ThemeProvider>
          <LoginScreen setup={setup} sessionEnded={sessionEnded} />
        </ThemeProvider>
      </CommonI18n>
    </QueryClientProvider>,
  )
}

describe('LoginScreen', () => {
  beforeEach(() => {
    vi.mocked(useBrand).mockReturnValue(brand)
    window.localStorage.clear()
    // jsdom has no matchMedia; ThemeProvider (via ThemeToggle) needs it.
    window.matchMedia = vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }))
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('switches to the setup form when the instance has no admin yet', async () => {
    mockFetch(true)
    renderScreen()
    expect(await findTitle('Set up the admin account')).toBeInTheDocument()
    expect(screen.getByLabelText('Setup token')).toHaveValue('')
  })

  it('stays on sign in once an admin exists', async () => {
    mockFetch(false)
    renderScreen()
    await waitFor(() => {
      expect(fetch).toHaveBeenCalledWith('/api/v1/auth/setup-status')
    })
    expect(await findTitle('Welcome back')).toBeInTheDocument()
    expect(screen.queryByLabelText('Setup token')).not.toBeInTheDocument()
  })

  it('hides the setup admin account link once an admin already exists', async () => {
    mockFetch(false)
    renderScreen()
    await findTitle('Welcome back')
    await waitFor(() => {
      expect(
        screen.queryByRole('button', { name: 'Set up admin account' }),
      ).not.toBeInTheDocument()
    })
    expect(screen.getAllByLabelText('Username')).toHaveLength(1)
  })

  it('shows no setup link when the setup status cannot be read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    renderScreen()
    await findTitle('Welcome back')
    expect(
      screen.queryByRole('button', { name: 'Set up admin account' }),
    ).not.toBeInTheDocument()
  })

  it('opens the setup form with the token pre-filled from the installer link', async () => {
    mockFetch(false)
    renderScreen('tok-from-installer')
    expect(await findTitle('Set up the admin account')).toBeInTheDocument()
    expect(screen.getByText('From your setup link')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Where do I find it?' }),
    ).toHaveAttribute('aria-expanded', 'false')
    expect(
      screen.getByText('sudo /usr/local/bin/testbin setup-token'),
    ).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Change' }))
    const token = screen.getByLabelText('Setup token')
    expect(token).toHaveValue('tok-from-installer')
    expect(token).toHaveFocus()
    // An admin already exists here, so signing in stays one click away.
    await userEvent.click(
      await screen.findByRole('button', { name: 'Switch to Sign in' }),
    )
    expect(await findTitle('Welcome back')).toBeInTheDocument()
  })

  it('points a container install at the log link and docker exec', async () => {
    mockFetch(false, 'container')
    renderScreen('tok-from-installer')
    expect(
      await screen.findByText(
        'sudo docker exec CONTAINER_NAME /app/testbin setup-token',
      ),
    ).toBeInTheDocument()
    expect(screen.getByText(/container log/)).toBeInTheDocument()
    expect(screen.getByText(/APP_ADMIN_USERNAME/)).toBeInTheDocument()
  })

  it('tells a locked-out user how to recover from the server', async () => {
    vi.mocked(useBrand).mockReturnValue({
      ...brand,
      DocsURL: 'https://docs.test.example',
    })
    mockFetch(false)
    renderScreen()
    expect(await findTitle('Welcome back')).toBeInTheDocument()
    expect(screen.queryByText(/recover-admin/)).toBeNull()
    await userEvent.click(
      screen.getByRole('button', { name: /Locked out\?|lockedOut\.link/ }),
    )
    expect(
      await screen.findByText(
        'sudo /usr/local/bin/testbin recover-admin --username YOUR_USERNAME',
      ),
    ).toBeInTheDocument()
    const link = screen.getByRole('link', {
      name: /Emergency access|emergencyDocs/,
    })
    expect(link).toHaveAttribute(
      'href',
      'https://docs.test.example/emergency-access',
    )
  })

  it('points to the Mac app and guest shell on a Mac VM instance', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : String(input)
        const body = url.includes('/login-options')
          ? { local_vm: true }
          : url.includes('/oauth/providers')
            ? []
            : { needs_setup: false, enabled: false }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    renderScreen()
    await findTitle('Welcome back')
    await userEvent.click(
      screen.getByRole('button', { name: /Locked out\?|lockedOut\.link/ }),
    )
    expect(await screen.findByText('testbin-cli vm shell')).toBeInTheDocument()
    expect(
      screen.getByText(
        'sudo APP_DATA_DIR=/var/lib/testbin/data /usr/local/bin/testbin recover-admin --username YOUR_USERNAME',
      ),
    ).toBeInTheDocument()
  })

  it('shows a quiet attribution footer with safe external links', async () => {
    mockFetch(false)
    renderScreen()
    expect(await findTitle('Welcome back')).toBeInTheDocument()
    const link = screen.getByRole('link', { name: /TheAuth|theAuthLabel/ })
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')
  })

  it('does not show the recovery hint while setting up the first admin', async () => {
    mockFetch(true)
    renderScreen()
    expect(await findTitle('Set up the admin account')).toBeInTheDocument()
    expect(
      screen.queryByText('sudo testbin recover-admin'),
    ).not.toBeInTheDocument()
  })

  it('explains a sign-out caused by an ended session', async () => {
    mockFetch(false)
    renderScreen(undefined, true)
    expect(await findTitle('Welcome back')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent(
      /signed out|sessionEnded\.notice/,
    )
  })

  it('shows no sign-out notice on a normal visit', async () => {
    mockFetch(false)
    renderScreen()
    expect(await findTitle('Welcome back')).toBeInTheDocument()
    expect(
      screen.queryByText(/signed out|sessionEnded\.notice/),
    ).not.toBeInTheDocument()
  })

  it('keeps a return visit light and stages only the first admin', async () => {
    const scene = () =>
      screen
        .getByRole('main')
        .querySelector('[data-art]')
        ?.getAttribute('data-art')
    const first = renderScreen()
    const title = await findTitle('Welcome back')
    expect(screen.getByRole('main')).toContainElement(title)
    expect(scene()).toBeUndefined()
    first.unmount()
    mockFetch(true)
    renderScreen('token-from-link')
    await waitFor(() => expect(scene()).toBe('account'))
    expect(screen.getByRole('button', { name: 'Start' })).toBeInTheDocument()
  })

  it('shows the approval panel when quick dev login is held for approval', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : String(input)
        const body = url.endsWith('/api/v1/auth/login')
          ? {
              approval_required: true,
              approval_id: 'la_test123',
              approval_expires_at: new Date(Date.now() + 300000).toISOString(),
              approval_match: 57,
            }
          : url.endsWith('/api/v1/auth/setup-status')
            ? { needs_setup: false }
            : url.includes('/oauth/providers')
              ? []
              : { enabled: true }
        return Promise.resolve(
          new Response(JSON.stringify(body), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      }),
    )
    renderScreen()
    await userEvent.click(
      await screen.findByRole('button', { name: /Quick dev login/ }),
    )
    expect(await screen.findByTestId('approval-match')).toHaveTextContent('57')
  })
  it('mounts the lazy demo entry without stealing focus and reaches it by keyboard', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : String(input)
        calls.push(url)
        const body = url.endsWith('/api/v1/demo')
          ? { enabled: true }
          : url.endsWith('/api/v1/auth/setup-status')
            ? { needs_setup: false }
            : url.includes('/oauth/providers')
              ? []
              : { enabled: false }
        return Promise.resolve(
          new Response(JSON.stringify(body), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      }),
    )
    const demoI18n = i18next.createInstance()
    await demoI18n.use(initReactI18next).init({
      lng: 'en',
      ns: ['common', 'uiShared', 'signIn', 'demo'],
      defaultNS: 'common',
      resources: {
        en: {
          common: commonEn,
          uiShared: uiSharedEn,
          signIn: signInEn,
          demo: demoEn,
        },
      },
    })
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={demoI18n}>
          <ThemeProvider>
            <LoginScreen />
          </ThemeProvider>
        </I18nextProvider>
      </QueryClientProvider>,
    )
    const user = userEvent.setup()
    const username = await screen.findByLabelText('Username')
    username.focus()
    const demo = await screen.findByRole('button', { name: 'Explore the demo' })
    expect(username).toHaveFocus()
    const MAX_TABS = 40
    for (let i = 0; i < MAX_TABS && document.activeElement !== demo; i++) {
      await user.tab()
    }
    expect(demo).toHaveFocus()
    await user.keyboard('{Enter}')
    await waitFor(() => {
      expect(calls.some((u) => u.endsWith('/api/v1/demo/session'))).toBe(true)
    })
  })
})
