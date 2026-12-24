import type { ReactElement } from 'react'
import { render } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import en from '../../../locales/en/projectSetup.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['projectSetup'],
  defaultNS: 'projectSetup',
  resources: { en: { projectSetup: en } },
  interpolation: { escapeValue: false },
})

export function renderSetup(ui: ReactElement) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>{ui}</I18nextProvider>
    </QueryClientProvider>,
  )
}

export interface SetupCall {
  method: string
  url: string
  body?: string
}

// Serves projects "from" and "to": they differ in one quota limit and one protection.
export function setupServer(calls: SetupCall[]) {
  const state: Record<string, unknown> = {
    from: 10,
    to: 5,
    hook: 'failed',
  }
  return (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    calls.push({ method, url, body: init?.body as string | undefined })
    const reply = (body: unknown, status = 200) =>
      Promise.resolve({
        ok: status < 300,
        status,
        headers: new Headers(),
        json: () => Promise.resolve(body),
      } as unknown as Response)
    const id = url.includes('/from') ? 'from' : 'to'
    if (url === '/api/v1/projects') {
      return reply([
        { id: 'from', name: 'source' },
        { id: 'to', name: 'target' },
      ])
    }
    if (url === `/api/v1/projects/${id}`) return reply({ id, name: id })
    if (url.startsWith('/api/v1/projects/') && url.endsWith('/quota')) {
      if (method === 'PUT') {
        const sent = JSON.parse(init?.body as string) as { max_apps: number }
        state[id] = sent.max_apps
      }
      return reply({
        effective_limits: {
          max_apps: state[id],
          max_databases: 0,
          max_memory_mb: 0,
          max_cpu: 0,
          max_previews: 0,
        },
        limits: {
          max_apps: state[id],
          max_databases: 0,
          max_memory_mb: 0,
          max_cpu: 0,
          max_previews: 0,
        },
        usage: { apps: 7, databases: 0, memory_mb: 0, cpu: 0, previews: 0 },
      })
    }
    if (url.endsWith('/environments')) {
      return reply([
        {
          id: `${id}-prod`,
          name: 'prod',
          kind: 'production',
          protected: id === 'to',
        },
      ])
    }
    if (url.endsWith('/apps')) return reply([{ name: 'web' }])
    if (url === '/api/v1/apps/git-sources') {
      return reply([{ service_name: 'web' }])
    }
    if (url.endsWith('/webhook/register')) {
      state.hook = 'registered'
      return reply({ webhook_registration: { state: state.hook } })
    }
    if (url.endsWith('/git-source')) {
      return reply({ webhook_registration: { state: state.hook } })
    }
    if (url.endsWith('/webhook-deliveries')) return reply([])
    return reply({ error: 'not served' }, 404)
  }
}
