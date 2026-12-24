import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { ErrorsPanel } from './ErrorsPanel'
import commonEn from '../../locales/en/common.json'
import errorsEn from '../../locales/en/errors.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))
vi.mock('@/hooks/useBrand', () => ({
  useBrand: () => ({ BinaryName: 'testbrand', ShortName: 'testbrand' }),
}))

const access = vi.hoisted(() => ({ write: true }))
vi.mock('@/hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => access.write,
}))
vi.mock('@tanstack/react-router', () => ({
  useBlocker: () => ({ status: 'idle' }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['errors', 'common'],
  defaultNS: 'errors',
  resources: { en: { errors: errorsEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

const issue = {
  fingerprint: 'fp1',
  title: 'TypeError: boom',
  level: 'error',
  status: 'open',
  count: 4,
  first_seen_ns: 1,
  last_seen_ns: 2,
}

function mockApi(enabled: boolean, issues: unknown[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      const body = url.includes('/error-tracking')
        ? { enabled, endpoint: 'https://cp.example.com/api/v1/sentry/1' }
        : issues
      return Promise.resolve(
        new Response(JSON.stringify(body), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    }),
  )
}

function renderPanel() {
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <ErrorsPanel app="web" />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('ErrorsPanel states', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    access.write = true
  })

  it('shows only the setup card when tracking is off', async () => {
    mockApi(false, [])
    renderPanel()
    expect(await screen.findByText(/Error tracking is off/)).toBeInTheDocument()
    expect(screen.queryByText('Status')).not.toBeInTheDocument()
    expect(screen.queryByText('No errors')).not.toBeInTheDocument()
  })

  it('shows a calm empty state without filters when tracking is on and there are no issues', async () => {
    mockApi(true, [])
    renderPanel()
    expect(await screen.findByText('No errors')).toBeInTheDocument()
    expect(screen.queryByText('Status')).not.toBeInTheDocument()
    expect(screen.queryByText('Window')).not.toBeInTheDocument()
  })

  it('shows filters and issues when issues exist', async () => {
    mockApi(true, [issue])
    renderPanel()
    expect(await screen.findByText('TypeError: boom')).toBeInTheDocument()
    expect(screen.getByText('Status')).toBeInTheDocument()
    expect(screen.getByText('Window')).toBeInTheDocument()
  })

  it('clears the ticks when the search changes', async () => {
    mockApi(true, [issue])
    renderPanel()
    const name = 'Select TypeError: boom'
    fireEvent.click(await screen.findByRole('checkbox', { name }))
    expect(await screen.findByText('1 of 1 shown selected')).toBeInTheDocument()
    const search = screen.getByRole('searchbox')
    fireEvent.change(search, { target: { value: 'boom' } })
    expect(await screen.findByText('0 of 1 shown selected')).toBeInTheDocument()
    fireEvent.change(search, { target: { value: '' } })
    expect(screen.getByRole('checkbox', { name })).not.toBeChecked()
  })

  it('offers no ticks without write access', async () => {
    access.write = false
    mockApi(true, [issue])
    renderPanel()
    expect(
      await screen.findByText(/do not have access to change/),
    ).toBeInTheDocument()
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
  })
})
