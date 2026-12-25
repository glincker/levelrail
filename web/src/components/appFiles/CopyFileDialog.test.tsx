import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import appFilesEn from '../../locales/en/appFiles.json'
import { CopyFileDialog } from './CopyFileDialog'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  useBlocker: () => ({ status: 'idle' }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['appFiles'],
  defaultNS: 'appFiles',
  resources: { en: { appFiles: appFilesEn } },
  interpolation: { escapeValue: false },
})

const source = {
  path: '/etc/log.yaml',
  mode: '0644',
  secret: false,
  redacted: false,
  size_bytes: 11,
  content: 'level: info',
}

afterEach(() => vi.unstubAllGlobals())

describe('CopyFileDialog', () => {
  it('replaces a different file only after that app is ticked', async () => {
    const fetchMock = vi.fn((input: string, init?: RequestInit) => {
      const body =
        init?.method === 'PUT'
          ? {}
          : input === '/api/v1/apps'
            ? [{ name: 'demo' }, { name: 'fresh' }, { name: 'other' }]
            : {
                files: input.includes('/other/')
                  ? [{ ...source, content: 'level: debug' }]
                  : [],
              }
      return Promise.resolve(new Response(JSON.stringify(body)))
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <CopyFileDialog appName="demo" file={source} onClose={vi.fn()} />
        </I18nextProvider>
      </QueryClientProvider>,
    )

    await user.click(await screen.findByRole('checkbox', { name: 'fresh' }))
    await user.click(screen.getByRole('checkbox', { name: 'other' }))
    expect(screen.queryByRole('checkbox', { name: 'demo' })).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Compare' }))

    expect(
      await screen.findByRole('checkbox', { name: 'other' }),
    ).not.toBeChecked()
    await user.click(screen.getByRole('button', { name: 'Copy to 1 app' }))

    expect(await screen.findByText('Copied to 1 app.')).toBeInTheDocument()
    const puts = fetchMock.mock.calls.filter(([, i]) => i?.method === 'PUT')
    expect(puts.map(([url]) => url)).toEqual(['/api/v1/apps/fresh/files'])
  })
})
