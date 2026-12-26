import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import en from '../../../locales/en/dbOverview.json'
import { HealthFiguresCard } from './HealthFiguresCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dbOverview'],
  defaultNS: 'dbOverview',
  resources: { en: { dbOverview: en } },
  interpolation: { escapeValue: false },
})

function show(body: object) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(body)))),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <HealthFiguresCard name="main" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

it('says a figure is missing instead of showing zero', async () => {
  show({
    availability: 'measured',
    connections_used: 3,
    connections_max: 100,
    long_query_seconds: 60,
  })
  expect(await screen.findByText('3 of 100')).toBeInTheDocument()
  expect(screen.getAllByText(en.figures.missing)).toHaveLength(2)
})

it('says why nothing is measured', async () => {
  show({ availability: 'suspended' })
  expect(await screen.findByText(en.figures.suspended)).toBeInTheDocument()
})
