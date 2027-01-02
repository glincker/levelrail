import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppImportConnect } from './AppImportConnect'
import commonEn from '../locales/en/common.json'
import migrationEn from '../locales/en/migration.json'
import { oversizedFile, unreadableFile } from '../test/badFiles'
import { createTestQueryClient } from '@/test/testQueryClient'

function bodyOf(init: RequestInit | undefined): unknown {
  return typeof init?.body === 'string' ? JSON.parse(init.body) : null
}

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['migration'],
  defaultNS: 'migration',
  resources: { en: { common: commonEn, migration: migrationEn } },
  interpolation: { escapeValue: false },
})

function renderConnect() {
  const queryClient = createTestQueryClient()
  return render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={queryClient}>
        <AppImportConnect onCreated={vi.fn()} />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('AppImportConnect source picker', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('tests the chosen platform without creating a job', async () => {
    const user = userEvent.setup()
    const fn = vi.fn(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve({
            ok: true,
            platform: 'caprover',
            apps: 2,
            databases: 0,
            unsupported: 0,
            servers: [],
            volumes: 0,
            domains: 1,
            crons: 0,
            warnings: [],
          }),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fn)
    renderConnect()

    await user.click(screen.getByRole('button', { name: 'CapRover' }))
    expect(
      screen.getByRole('heading', { name: 'Connect to CapRover' }),
    ).toBeTruthy()
    expect(screen.getByLabelText('Password')).toBeTruthy()
    const test = screen.getByRole('button', { name: 'Test connection' })
    expect((test as HTMLButtonElement).disabled).toBe(true)

    await user.type(
      screen.getByLabelText('CapRover URL'),
      'https://captain.example.com',
    )
    await user.type(screen.getByLabelText('Password'), 'fake-password')
    await user.click(test)

    expect(await screen.findByText(/Connected to CapRover/)).toBeTruthy()
    const [url, init] = fn.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/v1/migration/apps/test')
    expect(bodyOf(init)).toMatchObject({
      platform: 'caprover',
      url: 'https://captain.example.com',
    })
    expect(fn).toHaveBeenCalledTimes(1)
  })

  it('keeps the pasted snapshot and says why a file was not loaded', async () => {
    const user = userEvent.setup()
    renderConnect()
    await user.click(
      screen.getByRole('button', {
        name: migrationEn.appImport.connect.mode.docker,
      }),
    )
    const box = screen.getByLabelText(
      migrationEn.appImport.connect.fileLabel.docker,
    )
    await user.type(box, 'snapshot')
    const input = screen.getByLabelText(
      migrationEn.appImport.connect.snapshotFile,
    )
    for (const [file, message] of [
      [oversizedFile('big.json'), 'big.json is too large to read here.'],
      [unreadableFile('gone.json'), 'gone.json could not be read.'],
    ] as const) {
      fireEvent.change(input, { target: { files: [file] } })
      await screen.findByText(message)
      expect(box).toHaveValue('snapshot')
    }
  })

  it('shows the network options without opening anything', () => {
    renderConnect()

    expect(
      screen.getByRole('group', {
        name: migrationEn.appImport.connect.network,
      }),
    ).toBeTruthy()
    expect(
      screen.getByRole('checkbox', {
        name: migrationEn.appImport.connect.private,
      }),
    ).toBeTruthy()
  })
})
