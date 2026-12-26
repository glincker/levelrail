import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/pluginProblems.json'
import PluginProblemsCard from './PluginProblemsCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['pluginProblems'],
  defaultNS: 'pluginProblems',
  resources: { en: { pluginProblems: en } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

describe('PluginProblemsCard', () => {
  it('shows the load failure with a retry', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <PluginProblemsCard />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(await screen.findByText(en.title)).toBeTruthy()
    expect(screen.getByRole('button', { name: /retry/i })).toBeTruthy()
  })

  it('says why the output of a run with a credential is hidden', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        const body = url.includes('/plugin-diagnostics/')
          ? {
              name: 'example',
              failures: 2,
              exit_code: 1,
              captured_at: '2026-10-17T12:00:00Z',
              output: [],
              output_withheld: true,
            }
          : {
              items: [
                { id: 'a', kind: 'plugin_down', subject: 'example', title: '' },
                {
                  id: 'b',
                  kind: 'plugin_source_failing',
                  subject: 'Default',
                  title: '',
                  params: { name: 'Default', saved_at: '2026-10-16T12:00:00Z' },
                },
              ],
            }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <PluginProblemsCard />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: en.showOutput }))
    expect(await screen.findByText(en.outputHidden)).toBeTruthy()
    expect(screen.getByText('Exit code: 1')).toBeTruthy()
    expect(screen.getByText(/^Kept at: /)).toBeTruthy()
    expect(screen.getAllByText(/using the saved copy from/)).not.toHaveLength(0)
  })
})
