import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { RecentActivity } from './RecentActivity'
import { LAST_HOME_VISIT_KEY } from '../../lib/lastHomeVisit'
import {
  resetProjectScopeForTests,
  setProjectScope,
} from '../../lib/projectScope'
import {
  activateEnvironmentScope,
  resetEnvironmentScopeForTests,
  setEnvironmentScope,
} from '../../lib/environmentScope'
import commonEn from '../../locales/en/common.json'
import dashboardEn from '../../locales/en/dashboard.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['dashboard', 'common'],
  defaultNS: 'dashboard',
  fallbackNS: 'common',
  resources: { en: { dashboard: dashboardEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      to,
      ...rest
    }: {
      children?: ReactNode
      to?: string
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={to} {...rest}>
        {children}
      </a>
    ),
  }
})

const item = (id: string, app: string, at: string) => ({
  id,
  app,
  status: 'ready',
  trigger: 'manual',
  reason_code: '',
  image: 'nginx',
  commit_sha: '',
  branch: '',
  started_at: at,
  finished_at: at,
})

let urls: string[] = []
function stubItems(items: unknown[]) {
  urls = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      urls.push(String(url))
      const body = String(url).includes('/api/v1/deployments')
        ? { items, next_cursor: '' }
        : []
      return Promise.resolve({
        ok: true,
        status: 200,
        headers: new Headers(),
        json: () => Promise.resolve(body),
      } as unknown as Response)
    }),
  )
}

function renderCard() {
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <RecentActivity sample={[]} />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

beforeEach(() => {
  window.localStorage.clear()
  resetProjectScopeForTests()
  resetEnvironmentScopeForTests()
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RecentActivity', () => {
  it('lists a deploy of an app outside the home sample', async () => {
    stubItems([item('d7', 'seventh-app', '2026-12-01T00:00:00Z')])
    renderCard()
    expect((await screen.findAllByText('seventh-app'))[0]).toBeInTheDocument()
  })

  it('sends the environment and project scope with a limit', async () => {
    stubItems([])
    setProjectScope('p1')
    activateEnvironmentScope(true)
    setEnvironmentScope('env_production')
    renderCard()
    await screen.findByText('No deploys yet for the apps in this scope.')
    const url = urls.find((u) => u.includes('/api/v1/deployments')) ?? ''
    expect(url).toContain('limit=6')
    expect(url).toContain('project=p1')
    expect(url).toContain('environment=env_production')
  })

  it('marks only deploys newer than the last visit', async () => {
    window.localStorage.setItem(
      LAST_HOME_VISIT_KEY,
      String(Date.parse('2026-12-10T00:00:00Z')),
    )
    stubItems([
      item('a', 'fresh', '2026-12-11T00:00:00Z'),
      item('b', 'old', '2026-12-09T00:00:00Z'),
    ])
    renderCard()
    await screen.findAllByText('old')
    expect(screen.getAllByText('New')).toHaveLength(1)
  })

  it('marks nothing on the first visit', async () => {
    stubItems([item('a', 'fresh', '2026-12-11T00:00:00Z')])
    renderCard()
    await screen.findAllByText('fresh')
    expect(screen.queryByText('New')).toBeNull()
  })
})
