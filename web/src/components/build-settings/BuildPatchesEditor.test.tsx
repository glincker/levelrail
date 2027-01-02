import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { BuildPatchesEditor } from './BuildPatchesEditor'
import type { BuildSettings } from './buildSettingsForm'
import en from '../../locales/en/buildPatches.json'
import commonEn from '../../locales/en/common.json'
import { oversizedFile, unreadableFile } from '@/test/badFiles'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))
vi.mock('../../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['buildPatches', 'common'],
  defaultNS: 'buildPatches',
  resources: { en: { buildPatches: en, common: commonEn } },
  interpolation: { escapeValue: false },
})

const settings: BuildSettings = {
  builder: 'dockerfile',
  dockerfile_path: '',
  target: '',
  no_cache: false,
  provider: '',
  has_git_source: true,
  providers: [],
  max_value_bytes: 64,
  dockerfile_override: '',
  patches: [{ name: 'a.diff', diff: 'one' }],
  override_max_bytes: 1000,
  patch_max_count: 5,
  patch_max_bytes: 1000,
}

afterEach(() => vi.unstubAllGlobals())

describe('BuildPatchesEditor', () => {
  it('sends added and reordered patches in order on save', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(Response.json(settings)))
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <BuildPatchesEditor appName="web" settings={settings} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await user.click(screen.getByRole('button', { name: 'Paste patch' }))
    await user.type(screen.getByLabelText('Diff of patch 2'), 'two')
    await user.click(screen.getByRole('button', { name: 'Move patch 2 up' }))
    await user.click(screen.getByRole('button', { name: 'Save overrides' }))
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    const calls = fetchMock.mock.calls as unknown as [
      string,
      { body: string },
    ][]
    const body = JSON.parse(calls[0]?.[1].body ?? '') as {
      patches: { name: string; diff: string }[]
    }
    expect(body.patches.map((p) => p.diff)).toEqual(['two', 'one'])
  })

  it('loads the good patches and names the ones it cannot read', async () => {
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <BuildPatchesEditor appName="web" settings={settings} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await user.upload(screen.getByLabelText('Add files'), [
      new File(['two'], 'b.diff'),
      oversizedFile('big.diff'),
      unreadableFile('gone.diff'),
    ])
    expect(
      await screen.findByText(
        'big.diff is too large to read here. gone.diff could not be read.',
      ),
    ).toBeInTheDocument()
    expect(screen.getByLabelText('Diff of patch 2')).toHaveValue('two')
    expect(screen.queryByLabelText('Diff of patch 3')).not.toBeInTheDocument()
  })
})
