import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { CloudflareBadge } from './CloudflareBadge'
import { PendingChip } from './SourceFilterBar'
import domainsEn from '../../locales/en/accessSetup.json'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => (
    <a href="/hub">{children}</a>
  ),
}))
vi.mock('../BrandIcon', () => ({ BrandIcon: () => null }))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['accessSetup'],
  defaultNS: 'accessSetup',
  resources: { en: { accessSetup: domainsEn } },
})

function wrap(node: ReactNode) {
  return render(<I18nextProvider i18n={i18n}>{node}</I18nextProvider>)
}

describe('CloudflareBadge', () => {
  it('shows for cloudflare rows with the hub link', () => {
    wrap(
      <CloudflareBadge
        row={{ source: 'cloudflare', zone_id: 'z1' }}
        withHubLink
      />,
    )
    expect(
      screen.getAllByText('Managed through your Cloudflare token').length,
    ).toBeGreaterThan(0)
    expect(screen.getByText('Managed in Cloudflare hub')).toBeTruthy()
  })
  it('stays hidden for levelrail rows', () => {
    wrap(<CloudflareBadge row={{ source: 'levelrail' }} />)
    expect(screen.queryByText('Cloudflare')).toBeNull()
  })
  it('renders the quiet pending chip', () => {
    wrap(<PendingChip />)
    expect(screen.getByRole('status').textContent).toBe(
      'Loading Cloudflare data',
    )
  })
})
