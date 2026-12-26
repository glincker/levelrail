import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../locales/en/envEditor.json'
import { PreviewEnvOverridesEditor } from './PreviewEnvOverridesEditor'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('./PreviewEnvExcludeRow', () => ({ PreviewEnvExcludeRow: () => null }))

const i18n = i18next.createInstance()
void i18n
  .use(initReactI18next)
  .init({ lng: 'en', resources: { en: { envEditor: en } } })

describe('PreviewEnvOverridesEditor', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('blocks a KEY=value key and confirms before removing', async () => {
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <PreviewEnvOverridesEditor
            appName="demo-app"
            overrides={{ SHARED: 'a' }}
            envKeys={[]}
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await user.type(screen.getByLabelText('Env var'), 'A=b')
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'Remove SHARED' }))
    expect(screen.getByText('Remove SHARED?')).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
