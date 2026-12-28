import type { ReactNode } from 'react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import searchEn from '../../locales/en/packageSearch.json'
import { RebuildAffectedDialog } from './RebuildAffectedDialog'

vi.mock('@/hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['packageSearch'],
  defaultNS: 'packageSearch',
  resources: { en: { packageSearch: searchEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('RebuildAffectedDialog', () => {
  it('rebuilds only the apps that can be rebuilt', async () => {
    const posts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init?: RequestInit) => {
        await Promise.resolve()
        if (init?.method === 'POST') {
          posts.push(url)
          return Response.json({ app: 'web', deploy_id: 'd1' })
        }
        return Response.json({
          rebuild: url.includes('/web/')
            ? { available: true }
            : { available: false, reason: 'no_git_source' },
        })
      }),
    )
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={qc}>
        <I18nextProvider i18n={i18n}>
          <RebuildAffectedDialog apps={['web', 'api']} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: /affected apps: 2/i }))
    await screen.findByText(searchEn.rebuild.reasons.no_git_source)
    await user.click(
      await screen.findByRole('button', { name: /rebuild now: 1/i }),
    )
    expect(await screen.findByText(searchEn.rebuild.queued)).toBeDefined()
    expect(posts).toEqual(['/api/v1/apps/web/base-image/rebuild'])
  })
})
