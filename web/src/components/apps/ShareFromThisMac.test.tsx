import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it } from 'vitest'
import commonEn from '../../locales/en/common.json'
import { signInKeys } from '../../queries/signIn'
import { ShareFromThisMac } from './ShareFromThisMac'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
  interpolation: { escapeValue: false },
})

type DesktopWindow = Window & { __LEVELRAIL_DESKTOP__?: unknown }

function renderShare({
  appName = 'my-app',
  desktop = true,
  localVM = true,
} = {}) {
  if (desktop) (window as DesktopWindow).__LEVELRAIL_DESKTOP__ = true
  const client = new QueryClient()
  client.setQueryData(signInKeys.options, { local_vm: localVM })
  return render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={testI18n}>
        <ShareFromThisMac appName={appName} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('ShareFromThisMac', () => {
  afterEach(() => {
    delete (window as DesktopWindow).__LEVELRAIL_DESKTOP__
    window.location.hash = ''
  })

  it('sets the share fragment for the app', () => {
    renderShare()
    fireEvent.click(screen.getByRole('button', { name: 'Share from this Mac' }))
    expect(window.location.hash).toBe('#lr-desktop-share=my-app')
  })

  it.each([
    ['outside the desktop app', { desktop: false }],
    ['on another install', { localVM: false }],
    ['for a name outside a-z, 0-9 and dashes', { appName: 'My_App' }],
  ])('is hidden %s', (_, props) => {
    renderShare(props)
    expect(screen.queryByRole('button')).toBeNull()
  })
})
