import { render, screen, within } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/backupPlaces.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { CoverageRow } from '../../types/backupCoverage'
import { CopyPlacesSection } from './CopyPlacesSection'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['backupPlaces'],
  defaultNS: 'backupPlaces',
  resources: { en: { backupPlaces: en } },
  interpolation: { escapeValue: false },
})

function database(name: string, targetIds: string[]): CoverageRow {
  return {
    kind: 'database',
    name,
    state: 'unverified',
    primary_action: 'restore',
    total_bytes: 1,
    backup_count: 1,
    encrypted: true,
    copies: targetIds.length,
    places: targetIds.map((id, i) => ({
      target_id: id,
      role: i === 0 ? 'primary' : 'second',
      status: 'succeeded',
    })),
  }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('CopyPlacesSection', () => {
  it('marks a database with one local copy and not a replicated one', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : input.toString()
        const body = url.includes('/databases')
          ? ['orders', 'ledger'].map((name) => ({
              name,
              node_name: 'box-1',
              node_is_local: true,
            }))
          : url.includes('/nodes')
            ? [{ id: 'n1', name: 'box-1', is_local: true, region: 'eu' }]
            : []
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <CopyPlacesSection
            rows={[
              database('ledger', ['disk', 'cloud']),
              database('orders', ['disk']),
            ]}
            targets={[
              { id: 'disk', name: 'local-disk', provider: 'local' },
              { id: 'cloud', name: 'bucket', provider: 'r2' },
            ]}
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )

    const orders = screen.getByRole('listitem', { name: 'orders' })
    expect(
      await within(orders).findByText('Only on this server'),
    ).toBeInTheDocument()
    expect(within(orders).getByText('Same server')).toBeInTheDocument()

    const ledger = screen.getByRole('listitem', { name: 'ledger' })
    expect(within(ledger).getByText('Off site')).toBeInTheDocument()
    expect(within(ledger).getByText('2 or more places')).toBeInTheDocument()
  })

  it('shows the load error instead of a list when apps fail to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : input.toString()
        const failed = url.includes('/apps')
        return Promise.resolve(
          new Response(failed ? '{"error":"apps boom"}' : '[]', {
            status: failed ? 500 : 200,
          }),
        )
      }),
    )
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <CopyPlacesSection
            rows={[database('orders', ['disk'])]}
            targets={[{ id: 'disk', name: 'local-disk', provider: 'local' }]}
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(
      await screen.findByRole('button', { name: /retry/i }),
    ).toBeInTheDocument()
    expect(screen.queryByRole('listitem', { name: 'orders' })).toBeNull()
  })
})
