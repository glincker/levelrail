import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import networkProxyEn from '../../locales/en/networkProxy.json'
import { ProxyConfigCard } from './ProxyConfigCard'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['networkProxy'],
  defaultNS: 'networkProxy',
  resources: { en: { networkProxy: networkProxyEn } },
  interpolation: { escapeValue: false },
})

describe('ProxyConfigCard', () => {
  it('shows the route snippet and published ports', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json({
            routes: [
              {
                domain: 'web.example.com',
                app: 'web',
                node_id: 'n1',
                upstream: 'web:3000',
                snippet: 'web.example.com {\n\treverse_proxy web:3000\n}',
              },
            ],
            ports: [
              {
                app: 'web',
                node_id: 'n1',
                kind: 'published',
                container_port: 53,
                host_port: 5353,
                protocol: 'udp',
                bind: 'private',
              },
            ],
          }),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ProxyConfigCard />
      </QueryClientProvider>,
    )
    expect(
      await screen.findByText(/reverse_proxy web:3000/),
    ).toBeInTheDocument()
    expect(screen.getByText('5353')).toBeInTheDocument()
  })
})
