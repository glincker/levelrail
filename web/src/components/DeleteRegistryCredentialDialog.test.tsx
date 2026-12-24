import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { renderInRouter } from '@/test/renderInRouter'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { RegistryCredential } from '../types/registryCredential'
import { DeleteRegistryCredentialDialog } from './DeleteRegistryCredentialDialog'

vi.mock('../hooks/useIsRoot', () => ({
  useRootAnswer: () => ({ root: true, failed: false }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const login = (id: string, registry_host: string): RegistryCredential => ({
  id,
  name: `login-${id}`,
  registry_host,
  username: 'bot',
  created_at: '2026-09-01T10:00:00Z',
})

async function open(services: string[] | null) {
  const writes: string[] = []
  vi.stubGlobal('fetch', (url: string, init: RequestInit = {}) => {
    const json = (body: unknown, status = 200) =>
      Promise.resolve(new Response(JSON.stringify(body), { status }))
    if (init.method) {
      writes.push(`${init.method} ${url}`)
      return Promise.resolve(new Response(null, { status: 204 }))
    }
    if (url.endsWith('/usage')) {
      return services ? json({ services }) : json({ error: 'down' }, 500)
    }
    if (url.startsWith('/api/v1/settings/runtime')) {
      return json({ settings: [] })
    }
    return json([login('old', 'ghcr.io'), login('hub', 'docker.io')])
  })
  await renderInRouter(
    <DeleteRegistryCredentialDialog credential={login('old', 'ghcr.io')} />,
  )
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Delete' }))
  return { user, writes }
}

// Holds the first app write open so the page can be left in the middle of a run.
async function startRun() {
  const writes: string[] = []
  let release = () => {}
  vi.stubGlobal('fetch', (url: string, init: RequestInit = {}) => {
    const json = (body: unknown) =>
      Promise.resolve(new Response(JSON.stringify(body)))
    if (init.method === 'POST') {
      return Promise.resolve(new Response(null, { status: 204 }))
    }
    if (init.method) {
      writes.push(`${init.method} ${url}`)
      return new Promise<Response>((resolve) => {
        release = () => {
          resolve(new Response('{}'))
        }
      })
    }
    if (url.endsWith('/usage')) return json({ services: ['api', 'web'] })
    if (url.startsWith('/api/v1/settings/runtime')) {
      return json({ settings: [] })
    }
    if (url.includes('/tags?')) return json({ tags: [] })
    if (url.startsWith('/api/v1/apps/')) {
      return json({
        image: 'ghcr.io/acme/app:1',
        registry_credential: 'login-old',
      })
    }
    return json([login('old', 'ghcr.io'), login('next', 'ghcr.io')])
  })
  const root = createRootRoute()
  const index = createRoute({
    getParentRoute: () => root,
    path: '/',
    component: () => (
      <DeleteRegistryCredentialDialog credential={login('old', 'ghcr.io')} />
    ),
  })
  const pages = ['/other', '/login'].map((path) =>
    createRoute({ getParentRoute: () => root, path, component: () => null }),
  )
  const router = createRouter({
    routeTree: root.addChildren([index, ...pages]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await router.load()
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AllI18n>,
  )
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Delete' }))
  await user.selectOptions(
    await screen.findByLabelText('Replacement login'),
    'next',
  )
  await user.click(screen.getByRole('button', { name: /Move 2 apps/ }))
  await waitFor(() => {
    expect(writes).toHaveLength(1)
  })
  return { user, router, writes, release: () => release() }
}

describe('DeleteRegistryCredentialDialog', () => {
  it('stops the run when the page is left', async () => {
    const { user, router, writes, release } = await startRun()

    router.history.push('/other')
    await user.click(await screen.findByRole('button', { name: 'Leave' }))
    release()

    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/other')
    })
    expect(writes).toEqual(['PUT /api/v1/apps/api'])
  })

  it('lets an ended session reach sign in and writes nothing more', async () => {
    const { router, writes, release } = await startRun()

    router.history.push('/login')
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/login')
    })
    release()

    expect(
      screen.queryByRole('button', { name: 'Leave' }),
    ).not.toBeInTheDocument()
    expect(writes).toEqual(['PUT /api/v1/apps/api'])
  })

  it('deletes an unused login as before', async () => {
    const { user, writes } = await open([])

    expect(await screen.findByText('No app uses it.')).toBeInTheDocument()
    const buttons = screen.getAllByRole('button', { name: 'Delete' })
    await user.click(buttons[buttons.length - 1] as HTMLElement)
    expect(writes).toEqual(['DELETE /api/v1/registry-credentials/old'])
  })

  it('offers no login from another registry host', async () => {
    await open(['web'])

    expect(
      await screen.findByText(/no other login for ghcr\.io/),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('option', { name: 'login-hub' }),
    ).not.toBeInTheDocument()
  })

  it('says not checked, never unused, when usage cannot be read', async () => {
    await open(null)

    expect(await screen.findByText('Not checked')).toBeInTheDocument()
    expect(screen.queryByText('No app uses it.')).not.toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Delete anyway' }),
    ).toBeInTheDocument()
  })
})
