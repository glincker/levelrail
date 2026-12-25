import { QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ThemeProvider } from '../components/ThemeProvider'
import { clearStoredUsername } from '../lib/authStore'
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

beforeEach(() => {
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
        new Response(JSON.stringify(found ? body : {}), {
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

describe('setup link reopened in the same tab', () => {
  it('opens setup with the token, again after switching to sign in', async () => {
    const queryClient = createTestQueryClient()
    const router = createRouter({
      routeTree,
      context: { queryClient },
      history: createMemoryHistory({ initialEntries: ['/login'] }),
    })
    render(
      <AllI18n>
        <QueryClientProvider client={queryClient}>
          <ThemeProvider>
            <RouterProvider router={router} />
          </ThemeProvider>
        </QueryClientProvider>
      </AllI18n>,
    )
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
