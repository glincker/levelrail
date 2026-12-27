import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import buildCenterEn from '../../locales/en/buildCenter.json'
import commonEn from '../../locales/en/common.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { QueueCancelButton } from './QueueCancelButton'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['buildCenter', 'common'],
  defaultNS: 'buildCenter',
  resources: { en: { buildCenter: buildCenterEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

let allowed = true
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => allowed }),
}))

function renderButton() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <QueueCancelButton app="web" deployId="d1" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  allowed = true
  vi.unstubAllGlobals()
})

describe('QueueCancelButton', () => {
  it('cancels the deploy only after a confirm', async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(null))
    vi.stubGlobal('fetch', fetchMock)
    renderButton()

    await userEvent.click(
      screen.getByRole('button', { name: 'Cancel the build of web' }),
    )
    expect(fetchMock).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel build' }))

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/deploys/d1/cancel',
        { method: 'POST' },
      )
    })
  })

  it('is hidden without the deploy ability', () => {
    allowed = false
    renderButton()

    expect(screen.queryByRole('button')).toBeNull()
  })
})
