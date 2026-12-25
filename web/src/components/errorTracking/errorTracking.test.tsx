import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import errorTrackingEn from '../../locales/en/errorTracking.json'
import type { AppTracking, AppTrackingLink } from '../../types/trackingServers'
import { AppTrackingCard } from './AppTrackingCard'
import { DeployTrackingCard } from './DeployTrackingCard'
import { TrackingServersSection } from './TrackingServersSection'

const abilities = vi.hoisted(() => ({ allowed: true }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => abilities.allowed }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['errorTracking'],
  defaultNS: 'errorTracking',
  resources: { en: { errorTracking: errorTrackingEn } },
  interpolation: { escapeValue: false },
})

const link: AppTrackingLink = {
  id: 'l1',
  provider: 'glitchtip',
  provider_name: 'GlitchTip',
  connection: 'errors',
  project_name: 'web',
  project_url: 'https://e.example.com/acme/issues?project=1',
  sends_events: true,
  releases: [
    {
      deploy_id: 'd1',
      version: 'abc',
      status: 'sent',
      new_errors: 3,
      finished_at: '2026-12-24T10:00:00Z',
    },
  ],
}
const choice = {
  id: 'c1',
  name: 'errors',
  provider: 'glitchtip',
  provider_name: 'GlitchTip',
  projects: true,
}

function show(ui: ReactNode, reply: (url: string) => unknown) {
  const calls: { url: string; method: string; body: unknown }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push({
        url,
        method: init?.method ?? 'GET',
        body:
          typeof init?.body === 'string'
            ? (JSON.parse(init.body) as unknown)
            : undefined,
      })
      return Promise.resolve(
        new Response(JSON.stringify(reply(url)), { status: 200 }),
      )
    }),
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={client}>{ui}</QueryClientProvider>
    </I18nextProvider>,
  )
  return calls
}

function tracking(over: Partial<AppTracking>): AppTracking {
  return { links: null, connections: null, can_manage: false, ...over }
}

afterEach(() => {
  abilities.allowed = true
  vi.unstubAllGlobals()
})

describe('error tracking', () => {
  it('attaches a member to a new project without asking for one', async () => {
    const calls = show(<AppTrackingCard appName="web" />, () =>
      tracking({ connections: [choice] }),
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Attach' }))
    await waitFor(() => {
      expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
        connection_id: 'c1',
        project: '',
      })
    })
    expect(calls.some((c) => c.url.includes('/projects'))).toBe(false)
  })

  it('tells a member without a shared server to ask an admin', async () => {
    show(<AppTrackingCard appName="web" />, () => tracking({}))
    expect(await screen.findByText(errorTrackingEn.empty.member)).toBeTruthy()
  })

  it('links the new errors of a deploy and stays hidden without a server', async () => {
    show(<DeployTrackingCard appName="web" deployId="d1" />, () =>
      tracking({ links: [link] }),
    )
    expect(await screen.findByText('New errors: 3')).toBeTruthy()
    expect(
      screen
        .getByRole('link', { name: errorTrackingEn.release.open })
        .getAttribute('href'),
    ).toBe(link.project_url)
  })

  it('never asks the root only list for someone who is not root', () => {
    abilities.allowed = false
    const calls = show(<TrackingServersSection />, () => ({}))
    expect(calls).toHaveLength(0)
  })

  it('prefills the form from a server that runs here', async () => {
    show(<TrackingServersSection />, () => ({
      connections: null,
      providers: [
        {
          key: 'glitchtip',
          name: 'GlitchTip',
          key_url: 'https://e.example.com',
          scopes: 'org:read',
          projects: true,
          errors: true,
          beta: false,
        },
      ],
      suggestions: [
        {
          provider: 'glitchtip',
          app: 'tip',
          base_url: 'https://tip.example.com',
        },
      ],
    }))
    fireEvent.click(
      await screen.findByRole('button', {
        name: errorTrackingEn.servers.connectThis,
      }),
    )
    expect(
      (
        await screen.findByLabelText<HTMLInputElement>(
          errorTrackingEn.connect.url,
        )
      ).value,
    ).toBe('https://tip.example.com')
  })
})
