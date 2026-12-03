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

const urls: { data?: Pick<AppUrls, 'addresses'> } = {}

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
