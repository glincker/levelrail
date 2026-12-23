import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { VolumeActions } from './VolumeActions'
import appFilesEn from '../locales/en/appFiles.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['appFiles'],
  defaultNS: 'appFiles',
  resources: { en: { appFiles: appFilesEn } },
  interpolation: { escapeValue: false },
})

describe('VolumeActions', () => {
  it('keeps the wipe button disabled until the exact name is typed', async () => {
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <VolumeActions app="web" volume="data" />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await user.click(screen.getByRole('button', { name: 'Wipe' }))
    const confirm = screen
      .getAllByRole('button', { name: 'Wipe' })
      .find((b) => b.closest('[role="dialog"]'))
    expect(confirm).toBeDefined()
    expect(confirm).toBeDisabled()
    await user.type(screen.getByRole('textbox'), 'dat')
    expect(confirm).toBeDisabled()
    await user.type(screen.getByRole('textbox'), 'a')
    expect(confirm).toBeEnabled()
  })
})
