import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/pluginUses.json'
import { PluginUsesDialog, PluginUsesSummary } from './PluginUsesDialog'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['pluginUses'],
  defaultNS: 'pluginUses',
  resources: { en: { pluginUses: en } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

describe('PluginUsesDialog', () => {
  it('lists what stops and confirms what was shown', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${url}`)
        const body = url.includes('/plugin-uses/')
          ? {
              channels: [
                {
                  id: 'chn_1',
                  name: 'Ops',
                  enabled: true,
                  rules: [{ id: 'r1', name: 'cpu', app: 'web' }],
                  deploy_apps: [],
                  routes: [],
                  on_call: [],
                  device_login: false,
                },
              ],
              inline_rules: [],
              dns_provider: false,
              servers: [],
              panels: [],
              not_checked: ['servers'],
              in_use: true,
              fingerprint: 'abc',
            }
          : []
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <PluginUsesDialog name="example" action="remove" onClose={() => {}} />
        </I18nextProvider>
      </QueryClientProvider>,
    )

    expect(await screen.findByText('Alert rule cpu of web')).toBeTruthy()
    expect(screen.getByText('Could not check: servers')).toBeTruthy()
    expect(screen.getByText(en.subtitle.remove)).toBeTruthy()
    expect(en.subtitle.remove).toContain('saved secret values')
    fireEvent.click(screen.getByRole('button', { name: 'Remove anyway' }))
    await waitFor(() =>
      expect(calls).toContain(
        'DELETE /api/v1/plugins/example?confirm_uses=abc',
      ),
    )
  })

  it('says an unreadable list is unreadable, not unused', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <PluginUsesSummary error={new Error('boom')} onRetry={() => {}} />
      </I18nextProvider>,
    )
    expect(screen.getByRole('alert').textContent).toContain(en.unreadable)
    expect(screen.queryByText(en.none)).toBeNull()
  })
})
