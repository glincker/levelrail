import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import capacityEn from '../../locales/en/nodeCapacity.json'
import commonEn from '../../locales/en/common.json'
import nodesEn from '../../locales/en/nodes.json'
import { FreeSpaceDialog } from './FreeSpaceDialog'
import { NodeCertificatesCard } from './NodeCertificatesCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodes', 'nodeCapacity', 'common'],
  defaultNS: 'nodes',
  resources: {
    en: { nodes: nodesEn, nodeCapacity: capacityEn, common: commonEn },
  },
  interpolation: { escapeValue: false },
})

function respond(body: unknown) {
  return Promise.resolve(
    new Response(JSON.stringify(body), {
      headers: { 'content-type': 'application/json' },
    }),
  )
}

function renderWithClient(node: ReactNode) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>{node}</QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('node failure reasons', () => {
  it('keeps the dialog open when a cleanup only partly succeeds', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>((_url, init) => {
        const dry = (init?.body as string).includes('"dry_run":true')
        return respond({
          dry_run: dry,
          preview: { classes: [], total_bytes: 2048 },
          freed_bytes: 0,
          error: dry ? undefined : 'prune refused',
        })
      }),
    )
    renderWithClient(<FreeSpaceDialog nodeId="nd_1" />)
    fireEvent.click(screen.getByRole('button', { name: 'Free space' }))
    const confirm = await screen.findByRole('button', { name: /^Free 2/ })
    await vi.waitFor(() => {
      expect(confirm).toBeEnabled()
    })
    fireEvent.click(confirm)
    expect(await screen.findByText(/prune refused/)).toBeInTheDocument()
  })

  it('links a failing certificate renewal to its server', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>(() =>
        respond({
          warning_days: 30,
          critical_days: 7,
          certificates: [
            {
              kind: 'node',
              node_id: 'nd_1',
              name: 'edge-1',
              state: 'expiring',
              renewal_state: 'failing',
              consecutive_failures: 3,
            },
          ],
        }),
      ),
    )
    renderWithClient(<NodeCertificatesCard hasRemote />)
    expect(
      await screen.findByRole('link', { name: '3 failed attempts, see why' }),
    ).toBeInTheDocument()
  })
})
