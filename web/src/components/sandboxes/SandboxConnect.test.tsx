import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { SandboxesPage } from './SandboxesPage'

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    params,
  }: {
    children: React.ReactNode
    to: string
    params: { name: string }
  }) => <a href={to.replace('$name', params.name)}>{children}</a>,
}))
vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))
vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}))

function renderOne(expiresAt: string) {
  const row = {
    id: 'sb_1',
    name: 'box',
    source_app: 'web',
    ref: 'main',
    apps: ['web-box'],
    urls: [],
    status: 'ready',
    expires_at: expiresAt,
  }
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify([row])))),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SandboxesPage />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('Sandbox connect and logs', () => {
  it('offers logs and a copyable shell command when ready', async () => {
    renderOne('2099-01-01T00:00:00Z')
    const [logs] = await screen.findAllByText('logs')
    expect(logs?.getAttribute('href')).toBe('/apps/web-box/logs')
    expect(
      screen.getAllByRole('button', { name: 'connectFor' }).length,
    ).toBeGreaterThan(0)
  })

  it('drops them and the extend action once the time is up', async () => {
    renderOne('2000-01-01T00:00:00Z')
    await screen.findAllByText('box')
    expect(screen.queryAllByText('logs')).toEqual([])
    expect(screen.queryAllByRole('button', { name: 'connectFor' })).toEqual([])
    expect(screen.queryAllByRole('button', { name: 'extend.action' })).toEqual(
      [],
    )
  })
})
