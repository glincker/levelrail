import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import extensionsEn from '../../locales/en/extensions.json'
import { parseCatalogEntry } from '../../lib/nodeProviders/catalog'
import { ProviderModalHeader } from './ProviderModalHeader'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['extensions'],
  defaultNS: 'extensions',
  resources: { en: { extensions: extensionsEn } },
  interpolation: { escapeValue: false },
})

function row(over: Record<string, unknown>) {
  const e = parseCatalogEntry({
    id: 'scaleway',
    name: 'Scaleway',
    source: 'plugin',
    ...over,
  })
  if (!e) throw new Error('bad row')
  return e
}

function wrap(node: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}>{node}</QueryClientProvider>)
}

beforeEach(() => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response('[]'))),
  )
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('ProviderModalHeader', () => {
  it('shows summary, safe links and scope chips from the API', () => {
    wrap(
      <ProviderModalHeader
        providerId="scaleway"
        entry={row({
          summary: 'European cloud.',
          links: {
            docs_home: 'https://www.scaleway.com/en/docs/',
            console_home: 'https://console.scaleway.com/',
          },
          scopes: ['InstancesFullAccess', 'ProjectReadOnly'],
        })}
      />,
    )
    expect(screen.getByText('European cloud.')).toBeTruthy()
    const docs = screen.getByRole('link', { name: /docs for scaleway/i })
    expect(docs.getAttribute('href')).toBe('https://www.scaleway.com/en/docs/')
    expect(docs.getAttribute('target')).toBe('_blank')
    expect(docs.getAttribute('rel')).toBe('noopener noreferrer')
    expect(screen.getByRole('link', { name: /console/i })).toBeTruthy()
    expect(screen.getByText('Scaleway docs')).toBeTruthy()
    expect(screen.getByText('www.scaleway.com')).toBeTruthy()
    expect(screen.getByText('Token needs')).toBeTruthy()
    expect(screen.getByText('InstancesFullAccess')).toBeTruthy()
  })

  it('renders no links, scopes or summary when the API sent none', () => {
    wrap(<ProviderModalHeader providerId="fake" entry={row({ id: 'fake' })} />)
    expect(screen.queryAllByRole('link')).toHaveLength(0)
    expect(screen.queryByText('Token needs')).toBeNull()
  })

  it('drops a link that is not https', () => {
    wrap(
      <ProviderModalHeader
        providerId="fake"
        entry={row({
          id: 'fake',
          links: { docs_home: 'javascript:alert(1)', console_home: 'http://x' },
        })}
      />,
    )
    expect(screen.queryAllByRole('link')).toHaveLength(0)
  })

  it('falls back to the registry line for a built in with no summary', () => {
    wrap(<ProviderModalHeader providerId="hetzner" />)
    expect(
      screen.getByText('European cloud and bare metal servers.'),
    ).toBeTruthy()
    expect(screen.getByText('Hetzner')).toBeTruthy()
  })
})
