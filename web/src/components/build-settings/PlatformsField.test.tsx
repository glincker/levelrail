import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import gitSource from '../../locales/en/gitSource.json'
import type { BuildSettings } from './buildSettingsForm'
import { PlatformsField } from './PlatformsField'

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
  target: '',
  no_cache: false,
  provider: '',
  has_git_source: true,
  providers: [],
  max_value_bytes: 256,
  platform_choices: ['linux/amd64', 'linux/arm64'],
}

function show(s: BuildSettings, checked = false) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(Response.json(s))),
  )
  const onChange = vi.fn()
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <PlatformsField
          appName="web"
          settings={s}
          checked={checked}
          onChange={onChange}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return onChange
}

it('can be turned on when the registry is ready', async () => {
  const onChange = show(settings)
  await userEvent.click(screen.getByRole('checkbox'))
  expect(onChange).toHaveBeenCalledWith(true)
})

it('says what the registry lacks and still lets the option be turned off', async () => {
  const blocked = { ...settings, platforms_blocked: 'registry_key' }
  const onChange = show(blocked, true)
  expect(
    screen.getByText(gitSource.buildSettings.platformsBlocked.registry_key),
  ).toBeInTheDocument()
  await userEvent.click(screen.getByRole('checkbox'))
  expect(onChange).toHaveBeenCalledWith(false)
})

it('cannot be turned on while the registry is not ready', () => {
  show({ ...settings, platforms_blocked: 'registry_starting' })
  expect(screen.getByRole('checkbox')).toBeDisabled()
})
