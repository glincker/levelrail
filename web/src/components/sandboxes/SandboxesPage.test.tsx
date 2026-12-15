import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { SandboxesPage } from './SandboxesPage'

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))
vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({
    children,
    actions,
  }: {
    children: React.ReactNode
    actions?: React.ReactNode
  }) => (
    <div>
      {actions}
      {children}
    </div>
  ),
}))

function parseBody(init: RequestInit): Record<string, unknown> {
  return typeof init.body === 'string'
    ? (JSON.parse(init.body) as Record<string, unknown>)
    : {}
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SandboxesPage', () => {
  it('extend posts the hours as seconds to the extend endpoint', async () => {
    const calls: { url: string; body?: unknown }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          calls.push({ url, body: parseBody(init) })
          return Promise.resolve(new Response('{}'))
        }
        return Promise.resolve(
          new Response(
            JSON.stringify([
              {
                id: 'sb_1',
                name: 'try-login',
                kind: 'app',
                owner: 'me',
                project_id: 'p',
                environment_id: 'e',
                source_app: 'web',
                ref: 'main',
                apps: ['web'],
                urls: [],
                status: 'ready',
                created_at: '2026-12-15T00:00:00Z',
                expires_at: '2099-01-01T00:00:00Z',
              },
            ]),
          ),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SandboxesPage />
      </QueryClientProvider>,
    )
    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('button', { name: 'extend.action' }),
    )
    await user.click(screen.getByRole('button', { name: 'extend.confirm' }))
    await waitFor(() => {
      expect(calls).toHaveLength(1)
    })
    expect(calls[0]).toEqual({
      url: '/api/v1/sandboxes/sb_1/extend',
      body: { ttl_seconds: 3600 },
    })
  })
})
