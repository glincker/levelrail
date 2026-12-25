import { QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ThemeProvider } from '../components/ThemeProvider'
import { clearStoredUsername } from '../lib/authStore'
import { rememberSetupToken, rememberedSetupToken } from '../lib/setupTokenHash'
import { Route as loginRoute } from './login'
import { Route as rootRoute } from './__root'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

// routeTree.gen.ts is gitignored, so build a small tree of the page under test.
const routeTree = rootRoute.addChildren([
  loginRoute.update({
    id: '/login',
    path: '/login',
    getParentRoute: () => rootRoute,
  } as never),
])

let needsSetup = true

beforeEach(() => {
  needsSetup = true
  window.sessionStorage.clear()
  window.localStorage.clear()
  clearStoredUsername()
  window.history.replaceState(null, '', '/login')
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }))
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : String(input)
      const found = url.endsWith('/brand')
      const body = {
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
      return Promise.resolve(
        url.endsWith('/auth/setup-status')
          ? new Response(JSON.stringify({ needs_setup: needsSetup }))
          : new Response(JSON.stringify(found ? body : {}), {
              status: found ? 200 : 404,
            }),
      )
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState(null, '', '/')
})

function openSetupLink(token: string) {
  act(() => {
    window.history.replaceState(null, '', `/login#setup=${token}`)
    window.dispatchEvent(new HashChangeEvent('hashchange'))
  })
}

/** Every call is a fresh page load: a new router and an empty query cache. */
function loadPage() {
  const queryClient = createTestQueryClient()
  const router = createRouter({
    routeTree,
    context: { queryClient },
    history: createMemoryHistory({ initialEntries: ['/login'] }),
  })
  return render(
    <AllI18n>
      <QueryClientProvider client={queryClient}>
        <ThemeProvider>
          <RouterProvider router={router} />
        </ThemeProvider>
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('setup link after a reload', () => {
  it('keeps the token for this tab while there is no admin', async () => {
    window.history.replaceState(null, '', '/login#setup=tok1')
    const first = loadPage()
    expect(await screen.findByText('From your setup link')).toBeInTheDocument()
    expect(window.location.hash).toBe('')
    first.unmount()

    loadPage()
    expect(await screen.findByText('From your setup link')).toBeInTheDocument()
    expect(JSON.stringify({ ...window.localStorage })).not.toContain('tok1')
  })

  it('forgets the token once an admin exists', async () => {
    rememberSetupToken('tok1')
    needsSetup = false
    loadPage()
    await screen.findByRole('heading', { level: 1 })
    await waitFor(() => {
      expect(rememberedSetupToken()).toBeUndefined()
    })
    expect(screen.queryByText('From your setup link')).not.toBeInTheDocument()
  })
})

describe('setup link reopened in the same tab', () => {
  it('opens setup with the token, again after switching to sign in', async () => {
    // Sign in is only offered when there may be an admin.
    needsSetup = false
    loadPage()
    await screen.findByRole('heading', { level: 1 })

    openSetupLink('tok1')
    expect(await screen.findByText('From your setup link')).toBeInTheDocument()
    expect(window.location.hash).toBe('')

    await userEvent.click(
      screen.getByRole('button', { name: /already have an account|sign in/i }),
    )
    expect(screen.queryByText('From your setup link')).not.toBeInTheDocument()

    openSetupLink('tok1')
    expect(await screen.findByText('From your setup link')).toBeInTheDocument()
  })
})
