import type { AnchorHTMLAttributes, ComponentType, ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import settingsEn from '../../locales/en/settings.json'
import { Route } from './dr-report'
import { BrandProvider } from '@/components/BrandProvider'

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

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['settings'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn } },
  interpolation: { escapeValue: false },
})

const report = {
  id: 'rh_1',
  mode: 'run',
  state: 'partial',
  generated_at: '2026-01-01T00:00:00Z',
  max_backup_age_seconds: 0,
  concurrency: 1,
  allow_stale: false,
  items: [],
  summary: {
    total: 3,
    restorable: 3,
    succeeded: 1,
    failed: 2,
    skipped: 0,
    blocked: 0,
    worst_backup_age_seconds: 0,
  },
}

afterEach(() => vi.unstubAllGlobals())

describe('DR report retry', () => {
  it('retries only the failed items after a confirm', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(JSON.stringify(report), {
          status: init?.method === 'POST' ? 202 : 200,
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const Page = Route.options.component as ComponentType
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={new QueryClient()}>
          <BrandProvider>
            <Page />
          </BrandProvider>
        </QueryClientProvider>
      </I18nextProvider>,
    )
    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('button', { name: /retry 2 failed/i }),
    )
    await user.click(screen.getByRole('button', { name: 'Restore now' }))

    const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
    expect(post?.[0]).toMatch(/rehydrate\/run$/)
    expect(JSON.parse(post?.[1]?.body as string)).toEqual({
      allow_stale: false,
      only_failed: true,
    })
  })
})
