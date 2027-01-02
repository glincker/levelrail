import { render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import appContainersEn from '../../locales/en/appContainers.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AppDeclaredNetworksCard } from './AppDeclaredNetworksCard'
import type { DeclaredNetworks } from '../../types/appNetworks'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['appContainers'],
  defaultNS: 'appContainers',
  resources: { en: { appContainers: appContainersEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function renderCard(body: DeclaredNetworks) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response(JSON.stringify(body), { status: 200 })),
  )
  vi.stubGlobal('fetch', fetchMock)
  const view = render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <AppDeclaredNetworksCard appName="web" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return { ...view, fetchMock }
}

describe('AppDeclaredNetworksCard', () => {
  it('shows the address and why a release is blocked', async () => {
    renderCard({
      blocked_reason: 'subnet overlaps another network',
      networks: [
        {
          name: 'lan',
          docker_name: 'lr-net-lan',
          subnet: '172.28.5.0/24',
          ipv4_address: '172.28.5.10',
          aliases: ['front'],
          status: 'blocked',
          attachments: [
            { container: 'web-old', ip: '', aliases: [], detached: true },
          ],
        },
      ],
    })
    expect(await screen.findByText('172.28.5.10')).toBeInTheDocument()
    expect(screen.getByText('172.28.5.0/24')).toBeInTheDocument()
    expect(screen.getByText(/web-old/)).toHaveTextContent('not joined')
    expect(screen.getByRole('alert')).toHaveTextContent(
      'subnet overlaps another network',
    )
  })

  it('renders nothing when no network is declared', async () => {
    const { container, fetchMock } = renderCard({ networks: [] })
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })
})
