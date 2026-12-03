// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import appOverview from '../../locales/en/appOverview.json'
import appSetup from '../../locales/en/appSetup.json'
import { AppQrPanel } from './AppQrPanel'
import type { AppUrls } from '../../queries/appUrls'
import type { AppLanOpen } from '../../queries/appLanOpen'

const urls: { data?: Pick<AppUrls, 'addresses'> } = {}

const net: { data?: AppLanOpen } = {}
const mutate = vi.fn()

vi.mock('../../queries/appLanOpen', () => ({
  useAppLanOpen: () => net,
  useSetAppLanOpen: () => ({ mutate, isPending: false, error: null }),
}))
vi.mock('../../queries/appUrls', () => ({ useAppUrls: () => urls }))
vi.mock('../../hooks/useBrand', () => ({
  useBrand: () => ({ Name: 'Acme', LogoSVG: '' }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => (
    <a href="/domains">{children}</a>
  ),
}))

const local = { state: 'local_only', reason: 'local_host' } as const

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['appOverview', 'appSetup'],
  resources: { en: { appOverview, appSetup } },
  interpolation: { escapeValue: false },
})

function panel() {
  return render(
    <I18nextProvider i18n={testI18n}>
      <AppQrPanel
        appName="web"
        url="http://web.localhost:8080"
        shareUrl={null}
        reach={local}
      />
    </I18nextProvider>,
  )
}

afterEach(() => {
  cleanup()
  delete urls.data
  delete net.data
  mutate.mockClear()
})

describe('AppQrPanel locked state', () => {
  it('shows an explained placeholder and no scannable code', () => {
    panel()
    expect(screen.getByTestId('qr-locked')).toBeDefined()
    expect(screen.queryByTestId('app-qr')).toBeNull()
    expect(screen.getByRole('button', { name: /QR code locked/ })).toBeDefined()
    expect(screen.getByRole('status').textContent).toMatch(/this computer/)
    expect(screen.getByText('Add a domain')).toBeDefined()
    expect(screen.queryByText('Use private network address')).toBeNull()
  })

  it('offers the private network address only when the server reports it', async () => {
    urls.data = {
      addresses: [
        {
          kind: 'lan',
          url: 'http://192.168.1.4:8080',
          reachable_hint: 'reachable',
        },
      ],
    }
    panel()
    fireEvent.click(screen.getByText('Use private network address'))
    expect(await screen.findByTestId('app-qr')).toBeDefined()
    expect(screen.getByRole('status').textContent).toMatch(/private network/)
  })
})

const closed: AppLanOpen = {
  app: 'web',
  active: false,
  available: true,
  address: '192.168.1.4',
  host_port: 24000,
  ready: false,
  recreates: true,
  changes: [],
  default_seconds: 3600,
  max_seconds: 28800,
}

describe('AppQrPanel open on my network', () => {
  it('opens only after the preview is confirmed', () => {
    net.data = closed
    panel()
    fireEvent.click(screen.getByText('Open on my network'))
    expect(mutate).not.toHaveBeenCalled()
    expect(screen.getByText('192.168.1.4')).toBeDefined()
    fireEvent.change(screen.getByLabelText('Open for'), {
      target: { value: '14400' },
    })
    fireEvent.click(screen.getByText('Open it'))
    expect(mutate).toHaveBeenCalledWith({ seconds: 14400 })
  })

  it('says why opening is refused instead of hiding it', () => {
    net.data = { ...closed, available: false, blocked: 'not_http' }
    panel()
    expect(screen.getByText(/only apps with an HTTP port/i)).toBeDefined()
    expect(screen.queryByText('Open on my network')).toBeNull()
  })

  it('keeps the code locked while restarting and unlocks once ready', async () => {
    net.data = { ...closed, active: true, url: 'http://192.168.1.4:24000' }
    panel()
    expect(screen.queryByTestId('app-qr')).toBeNull()
    expect(screen.getByText('Close now')).toBeDefined()
    cleanup()
    net.data = { ...net.data, ready: true }
    panel()
    expect(await screen.findByTestId('app-qr')).toBeDefined()
  })
})
