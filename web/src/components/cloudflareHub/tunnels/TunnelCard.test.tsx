import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { TunnelCard } from './TunnelCard'
import hubEn from '../../../locales/en/cloudflareHub.json'
import type { Tunnel } from '../../../queries/cloudflareTunnels'

vi.mock('../../../queries/cloudflareTunnels', () => ({
  useTunnelStatus: () => ({ data: undefined }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['cloudflareHub'],
  defaultNS: 'cloudflareHub',
  resources: { en: { cloudflareHub: hubEn } },
  interpolation: { escapeValue: false },
})

function renderCard(status: Tunnel['status']) {
  const tunnel: Tunnel = {
    id: 't1',
    name: 'edge',
    status,
    created_at: '2026-01-01T00:00:00Z',
    managed: false,
    connectors: [],
    hostnames: [],
  }
  return render(
    <I18nextProvider i18n={testI18n}>
      <ul>
        <TunnelCard
          tunnel={tunnel}
          canWrite={false}
          onHostnames={vi.fn()}
          onRun={vi.fn()}
          onDelete={vi.fn()}
        />
      </ul>
    </I18nextProvider>,
  )
}

describe('TunnelCard', () => {
  it.each([
    ['down', hubEn.tunnels.whyDown],
    ['inactive', hubEn.tunnels.whyInactive],
    ['degraded', hubEn.tunnels.whyDegraded],
  ] as const)('says why a tunnel is %s', (status, why) => {
    renderCard(status)
    expect(screen.getByText(why)).toBeInTheDocument()
  })

  it('gives no reason for a healthy tunnel', () => {
    renderCard('healthy')
    expect(screen.queryByText(hubEn.tunnels.whyDown)).toBeNull()
    expect(screen.queryByText(hubEn.tunnels.whyDegraded)).toBeNull()
  })
})
