import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { LogSignaturesPanel } from './LogSignaturesPanel'
import logPipeline from '../locales/en/logPipeline.json'
import observability from '../locales/en/observability.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('./logPipeline/DropLineDialog', () => ({
  default: ({ appName }: { appName: string }) => <p>dialog {appName}</p>,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['observability', 'logPipeline'],
  defaultNS: 'observability',
  resources: { en: { observability, logPipeline } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('LogSignaturesPanel', () => {
  it('opens the drop dialog for one app only', async () => {
    const signature = {
      id: 'aaa111',
      template: 'health probe answered <num>',
      level: 'info',
      count: 2,
      first_seen: '2026-10-11T00:01:00Z',
      last_seen: '2026-10-11T00:50:00Z',
      buckets: [2],
      sample: '',
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ signatures: [signature] })),
        ),
      ),
    )
    const client = createTestQueryClient()
    const view = (app: string) => (
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={client}>
          <LogSignaturesPanel
            appName={app}
            onViewLines={() => undefined}
            onAlert={() => undefined}
          />
        </QueryClientProvider>
      </I18nextProvider>
    )
    const { rerender } = render(view('web'))
    await userEvent.click(
      await screen.findByRole('button', { name: logPipeline.drop.action }),
    )
    expect(await screen.findByText('dialog web')).toBeTruthy()
    rerender(view('api'))
    expect(screen.queryByText(/^dialog/)).toBeNull()
  })
})
