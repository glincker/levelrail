import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CheckDetail } from './CheckDetail'
import fixitEn from '../locales/en/fixit.json'
import commonEn from '../locales/en/common.json'
import inlineSettingsEn from '../locales/en/inlineSettings.json'
import type { DoctorCheck } from '../queries/systemDoctor'

vi.mock('../queries/fixit', () => ({ useFixForCheck: () => undefined }))
vi.mock('./doctorCheckCtas', () => ({ getCheckCta: () => undefined }))
const isRoot = vi.hoisted(() => ({ value: true }))
vi.mock('../hooks/useIsRoot', () => ({ useIsRoot: () => isRoot.value }))
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal()),
  Link: ({ to, children }: { to: string; children: React.ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('./settingsKit/RuntimeSettingsDialog', () => ({
  default: ({
    settingKeys,
    onClose,
  }: {
    settingKeys: string[]
    onClose: () => void
  }) => <button onClick={onClose}>{settingKeys.join(' ')}</button>,
}))
vi.mock('./ApiErrorAlert', () => ({
  ApiErrorAlert: () => <div role="alert">boom</div>,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['fixit', 'common', 'inlineSettings'],
  defaultNS: 'fixit',
  resources: {
    en: {
      fixit: fixitEn,
      common: commonEn,
      inlineSettings: inlineSettingsEn,
    },
  },
  interpolation: { escapeValue: false },
})

const check: DoctorCheck = {
  code: 'disk_space',
  name: 'Disk space',
  status: 'ok',
  message: 'Plenty of space',
}

function renderDetail(shown = check, onRecheck?: () => void) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={testI18n}>
        <CheckDetail check={shown} onRecheck={onRecheck} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  isRoot.value = true
})

const failing = (code: string): DoctorCheck => ({
  code,
  name: 'Some check',
  status: 'warn',
  message: 'Needs attention',
})

describe('CheckDetail actions', () => {
  it('edits the mapped setting and re-checks afterwards', async () => {
    const onRecheck = vi.fn()
    renderDetail(failing('backup_retention'), onRecheck)

    await userEvent.click(
      screen.getByRole('button', { name: 'Change Some check' }),
    )
    await userEvent.click(
      await screen.findByRole('button', {
        name: 'backup.default_retention_hours',
      }),
    )

    expect(onRecheck).toHaveBeenCalledTimes(1)
  })

  it('offers no setting button to someone who cannot change it, or for other codes', () => {
    isRoot.value = false
    renderDetail(failing('backup_retention'))
    isRoot.value = true
    renderDetail(failing('disk_space'))

    expect(screen.queryByRole('button', { name: /^Change/ })).toBeNull()
  })

  it('links build placement to the builders page', () => {
    renderDetail(failing('build_placement'))

    expect(screen.getByRole('link', { name: 'Open builders' })).toHaveAttribute(
      'href',
      '/nodes',
    )
  })
})

describe('CheckDetail explain', () => {
  it('does not fetch until opened, then shows the explanation', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          id: 'disk_space',
          plain: 'The disk is nearly full.',
          why: 'Builds fail.',
          next: 'Open Fixes.',
          fix_id: 'disk.reclaim',
          kind: 'auto',
        }),
        { status: 200 },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderDetail()
    expect(fetchMock).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Explain' }))
    expect(await screen.findByText('The disk is nearly full.')).toBeTruthy()
    expect(screen.getByText('disk.reclaim (auto)')).toBeTruthy()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('shows the error alert when the request fails', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(new Response('{}', { status: 404 })),
    )
    renderDetail()
    await userEvent.click(screen.getByRole('button', { name: 'Explain' }))
    expect(await screen.findByRole('alert')).toBeTruthy()
  })
})
