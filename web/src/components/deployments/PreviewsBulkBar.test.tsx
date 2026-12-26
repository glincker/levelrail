import type { ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { createInstance } from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import previewsEn from '@/locales/en/previews.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { PreviewsOverview } from './PreviewsOverview'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useBlocker: () => ({ status: 'idle' }),
    Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
  }
})

const i18n = createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { previews: previewsEn } },
  defaultNS: 'previews',
  interpolation: { escapeValue: false },
})

function row(n: number) {
  return {
    app_name: 'shop',
    pr_number: n,
    preview_app_id: `shop-pr-${n}`,
    branch: `feat/${n}`,
    status: 'active',
    created_at: `2026-01-0${n}T00:00:00Z`,
    ephemeral_databases: n === 1 ? [{ database_name: 'shop-pr-1-db' }] : [],
  }
}

function reply(status: number, body: unknown) {
  return Promise.resolve({
    ok: status < 300,
    status,
    json: () => Promise.resolve(body),
    text: () => Promise.resolve(JSON.stringify(body)),
  })
}

describe('PreviewsOverview bulk actions', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('asks before removing and reports a partial removal', async () => {
    let listed = [row(1), row(2)]
    const posts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          posts.push(url)
          // PR 2 stays listed: the server removed it only in part.
          if (url.includes('/1/'))
            listed = listed.filter((p) => p.pr_number !== 1)
          return reply(url.includes('/1/') ? 200 : 207, {})
        }
        if (url.endsWith('/preview-groups')) return reply(200, [])
        return reply(200, {
          limits: { max_per_app: 3, max_total: 10, live_total: listed.length },
          previews: listed,
        })
      }),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <PreviewsOverview />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    const oldest = await screen.findByRole('button', {
      name: 'Select next oldest',
    })
    fireEvent.click(oldest)
    fireEvent.click(oldest)
    fireEvent.click(screen.getByRole('button', { name: 'Remove' }))
    expect(screen.getByText(/shop-pr-1-db/)).toBeInTheDocument()
    expect(posts).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Remove 2 previews' }))

    expect(await screen.findByText('1 preview removed')).toBeInTheDocument()
    expect(screen.getByText(/Not fully removed/)).toBeInTheDocument()
    expect(posts).toEqual([
      '/api/v1/apps/shop/previews/1/teardown',
      '/api/v1/apps/shop/previews/2/teardown',
    ])
  })

  it('says when the databases could not be read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        url.endsWith('/preview-groups')
          ? reply(200, [])
          : reply(200, {
              limits: { max_per_app: 3, max_total: 10, live_total: 1 },
              previews: [{ ...row(2), databases_unknown: true }],
            }),
      ),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <PreviewsOverview />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Select next oldest' }),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Remove' }))
    expect(
      screen.getByText(previewsEn.overview.bulk.databasesUnknown),
    ).toBeInTheDocument()
    expect(screen.queryByText(previewsEn.overview.bulk.noDatabases)).toBeNull()
  })
})
