import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import gitBuildEn from '../locales/en/gitBuild.json'
import { ComposeProfilesCard } from './ComposeProfilesCard'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['gitBuild'],
  defaultNS: 'gitBuild',
  resources: { en: { gitBuild: gitBuildEn } },
  interpolation: { escapeValue: false },
})

describe('ComposeProfilesCard', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('saves the ticked profiles', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            selected: init?.method === 'PUT' ? ['jobs'] : [],
            available: ['jobs'],
          }),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <ComposeProfilesCard appName="shop" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await userEvent.click(await screen.findByRole('checkbox', { name: 'jobs' }))
    await userEvent.click(
      screen.getByRole('button', { name: gitBuildEn.composeProfiles.save }),
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/shop/compose-profiles',
        expect.objectContaining({ body: '{"profiles":["jobs"]}' }),
      )
    })
  })
})
