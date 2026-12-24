import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import gitSource from '../../locales/en/gitSource.json'
import { draftFrom, type BuildSettings } from './buildSettingsForm'
import { TargetStageField } from './TargetStageField'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { gitSource } },
  defaultNS: 'gitSource',
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

const settings: BuildSettings = {
  builder: 'dockerfile',
  dockerfile_path: '',
  base_directory: 'apps/web',
  target: 'old',
  no_cache: false,
  provider: '',
  has_git_source: true,
  providers: [],
  max_value_bytes: 256,
}

function show(s: BuildSettings, onChange = vi.fn()) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <TargetStageField
          id="t"
          appName="web"
          draft={draftFrom(s)}
          settings={s}
          onChange={onChange}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return onChange
}

it('offers the stages of the Dockerfile the app builds and keeps an unknown value', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        Response.json({
          dockerfile_stages: {
            Dockerfile: ['other'],
            'apps/web/Dockerfile': ['build', 'runtime'],
          },
        }),
      ),
    ),
  )
  const onChange = show(settings)
  const select = await screen.findByRole('combobox')
  expect(select).toHaveValue('old')
  expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual([
    'Last stage (default)',
    'old (not in the Dockerfile)',
    'build',
    'runtime',
  ])
  await userEvent.selectOptions(select, 'runtime')
  expect(onChange).toHaveBeenCalledWith('runtime')
})

it('stays a text field when the build uses a replaced Dockerfile', () => {
  const fetch = vi.fn()
  vi.stubGlobal('fetch', fetch)
  show({ ...settings, dockerfile_override: 'FROM scratch AS x' })
  expect(screen.getByRole('textbox')).toHaveValue('old')
  expect(fetch).not.toHaveBeenCalled()
})
