import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../locales/en/common.json'
import deployContextsEn from '../locales/en/deployContexts.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { DeployContextsCard } from './DeployContextsCard'

vi.mock('./EffectiveConfigPanel', () => ({
  EffectiveConfigPanel: () => null,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['deployContexts', 'common'],
  defaultNS: 'deployContexts',
  resources: { en: { deployContexts: deployContextsEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

describe('DeployContextsCard', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('refetches when retry is clicked and drops the button on success', async () => {
    const user = userEvent.setup()
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(Response.json({ error: 'boom' }, { status: 500 }))
      .mockImplementation(() => Promise.resolve(Response.json([])))
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <DeployContextsCard appName="web" />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await user.click(await screen.findByRole('button', { name: 'Retry' }))
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull()
    })
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})
