import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import commonEn from '../../locales/en/common.json'
import updatesEn from '../../locales/en/updates.json'
import type { UpdatePreflight } from '../../queries/updates'
import { UpgradePlanPreview } from './UpgradePlanPreview'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['updates', 'common'],
  defaultNS: 'updates',
  resources: { en: { updates: updatesEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

const pre = {
  state: 'upgrade_available',
  current_version: 'v1.0.0',
  latest_version: 'v1.1.0',
} as UpdatePreflight

function show(plan: object) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(plan)))),
  )
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <UpgradePlanPreview pre={pre} />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('UpgradePlanPreview', () => {
  it('shows the rollback commands verbatim', async () => {
    show({ rollback_commands: ['sudo levelrail rollback'] })
    expect(
      await screen.findByText(updatesEn.preflight.rollbackCommand),
    ).toBeInTheDocument()
    expect(document.body).toHaveTextContent('sudo levelrail rollback')
  })

  it('leaves the section out when there are none', async () => {
    show({})
    await vi.waitFor(() => expect(fetch).toHaveBeenCalled())
    expect(
      screen.queryByText(updatesEn.preflight.rollbackCommand),
    ).not.toBeInTheDocument()
  })
})
