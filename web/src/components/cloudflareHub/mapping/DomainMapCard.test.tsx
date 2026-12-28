import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { DomainMapCard } from './DomainMapCard'

vi.mock('@tanstack/react-router', () => ({
  useRouter: () => null,
  useMatches: () => [],
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))
vi.mock('../../domains/FixDomainsDialog', () => ({
  FixDomainsDialog: ({
    targets,
  }: {
    targets: { app: string; domain: string }[]
  }) => (
    <div role="dialog">
      {targets.map((t) => `${t.app}:${t.domain}`).join(',')}
    </div>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

const bodies: Record<string, unknown> = {
  '/api/v1/cloudflare/zones': {
    zones: [{ id: 'z1', name: 'example.com', settings: {} }],
  },
  '/api/v1/cloudflare/zones/z1/dns': { items: [] },
  '/api/v1/cloudflare/tunnels': { tunnels: [] },
  '/api/v1/domains': [
    { domain: 'api.example.com', service_name: 'api', kind: 'app' },
    { domain: 'api.other.test', service_name: 'api', kind: 'app' },
  ],
}

describe('DomainMapCard', () => {
  it('lists only domains in a connected zone and maps the chosen one', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(JSON.stringify(bodies[url] ?? {}), {
            status: url in bodies ? 200 : 404,
            headers: { 'Content-Type': 'application/json' },
          }),
        ),
      ),
    )
    renderWithQueryI18n(<DomainMapCard canWrite onSelectTab={vi.fn()} />)
    fireEvent.click(
      await screen.findByRole('button', { name: 'Map api.example.com' }),
    )
    expect(await screen.findByRole('dialog')).toHaveTextContent(
      'api:api.example.com',
    )
    expect(screen.queryByText('api.other.test')).toBeNull()
  })
})
