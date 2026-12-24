import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cloudflareHubKey } from '../../queries/cloudflareHub'
import { cloudflareZonesKey } from '../../queries/cloudflareZones'
import PublishDialog from './PublishDialog'
import { suggestHostname } from './suggestHostname'

const PLAN = {
  app_id: 'web',
  advice: { recommended: 'tunnel', reason: 'private_address' },
  service: 'https://host.docker.internal:443',
  tunnel_name: 'apps',
  dry_run: true,
  changes: [{ id: 'dns_record', action: 'replace', detail: 'A 192.0.2.1' }],
  needs_confirm: ['dns_record'],
  plan_hash: 'p1',
}

afterEach(() => vi.unstubAllGlobals())

describe('PublishDialog', () => {
  it('previews first and will not replace without confirm', async () => {
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (typeof init?.body === 'string') bodies.push(init.body)
        return Promise.resolve(
          new Response(JSON.stringify({ ...PLAN, tunnels: [] })),
        )
      }),
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    })
    client.setQueryData(cloudflareHubKey, { connected: true })
    client.setQueryData(cloudflareZonesKey, {
      zones: [{ id: 'z', name: 'example.com' }],
    })
    render(
      <QueryClientProvider client={client}>
        <PublishDialog app="web" onClose={() => undefined} />
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'preview' }))
    const apply = await screen.findByRole('button', { name: 'publish' })
    expect(apply).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox'))
    await waitFor(() => expect(apply).toBeEnabled())
    expect(bodies.every((b) => b.includes('"dry_run":true'))).toBe(true)
    fireEvent.click(apply)
    await waitFor(() =>
      expect(bodies.some((b) => b.includes('"plan_hash":"p1"'))).toBe(true),
    )
  })

  it('prefills from an existing domain', () => {
    expect(
      suggestHostname('web', ['shop.example.com'], ['example.com']),
    ).toEqual({ sub: 'shop', zone: 'example.com' })
  })
})
