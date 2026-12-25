import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import DomainMoveDialog from './DomainMoveDialog'
import { DomainMoveProgress } from './DomainMoveProgress'
import en from '../../locales/en/domainMoveAll.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['domainMoveAll'],
  defaultNS: 'domainMoveAll',
  resources: { en: { domainMoveAll: en } },
  interpolation: { escapeValue: false },
})

const plan = {
  from: 'old.com',
  to: 'new.io',
  plan_hash: 'h1',
  hidden_apps: 1,
  apps: [],
  mail_domains_not_changed: [],
  hosts: [
    {
      app: 'web',
      old_host: 'app.old.com',
      new_host: 'app.new.io',
      dns: 'ready',
      settings_copied: ['domain_waf'],
      settings_not_copied: [],
      blockers: [],
    },
    {
      app: 'vault',
      old_host: 'vault.old.com',
      new_host: 'vault.new.io',
      settings_copied: [],
      settings_not_copied: [],
      blockers: ['provider_access_rule'],
    },
  ],
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DomainMoveDialog', () => {
  it('shows the plan and starts exactly what was shown', async () => {
    const sent: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        let body: unknown = { moves: [] }
        if (url.endsWith('/plan')) body = plan
        else if (init?.method === 'POST') {
          sent.push(String(init.body as string))
          body = { id: 'm1', from: 'old.com', to: 'new.io', status: 'running' }
        }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    const user = userEvent.setup()
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={new QueryClient()}>
          <DomainMoveDialog from="old.com" to="new.io" onClose={() => {}} />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await user.click(screen.getByRole('button', { name: en.review }))
    expect(
      await screen.findByText(/a provider access rule protects it/),
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Move 1 host' }))
    await waitFor(() => {
      expect(sent).toHaveLength(1)
    })
    expect(sent[0]).toContain('"plan_hash":"h1"')
  })

  it('continues an undo that left old values saved only', async () => {
    const posted: string[] = []
    const body = {
      id: 'm1',
      from: 'old.com',
      to: 'new.io',
      status: 'needs_attention',
      undoing: true,
      hidden_apps: 0,
      updated_at: '2026-01-01T00:00:00Z',
      hosts: [],
      apps: [{ app: 'web', state: 'saved', variables: ['URL'] }],
    }
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') posted.push(url)
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    const user = userEvent.setup()
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={new QueryClient()}>
          <DomainMoveProgress id="m1" onClose={() => {}} />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(await screen.findByText(en.state.saved)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: en.undo })).toBeNull()
    await user.click(screen.getByRole('button', { name: en.resumeUndo }))
    await waitFor(() => {
      expect(posted).toHaveLength(1)
    })
    expect(posted[0]).toContain('/m1/resume')
  })
})
