import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import common from '../locales/en/common.json'
import pagesSites from '../locales/en/pagesSites.json'
import statusPage from '../locales/en/statusPage.json'
import storage from '../locales/en/storage.json'
import SitePreviewsCard from './pages/SitePreviewsCard'
import { StatusLivePreview } from './statusSettings/StatusLivePreview'
import { VolumeUsageList } from './storage/VolumeUsageList'
import type { StatusPageSettings } from '../queries/statusPage'
import { createTestQueryClient } from '@/test/testQueryClient'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common, pagesSites, statusPage, storage } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

const cards: [string, ReactNode][] = [
  ['volume usage', <VolumeUsageList key="v" />],
  ['site previews', <SitePreviewsCard key="s" name="docs" />],
  [
    'status preview',
    <StatusLivePreview key="p" settings={{} as StatusPageSettings} />,
  ],
]

describe('cards whose load failed', () => {
  it.each(cards)('%s offers a retry', async (_name, card) => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={i18n}>{card}</I18nextProvider>
      </QueryClientProvider>,
    )
    expect(
      (await screen.findAllByRole('button', { name: /retry|try again/i }))
        .length,
    ).toBeGreaterThan(0)
  })
})
