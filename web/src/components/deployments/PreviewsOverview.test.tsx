import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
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
    Link: ({
      children,
      params,
    }: {
      children: ReactNode
      params?: { name: string }
    }) => <a href={`/apps/${params?.name ?? ''}/previews`}>{children}</a>,
  }
})

const i18n = createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { previews: previewsEn } },
  defaultNS: 'previews',
  interpolation: { escapeValue: false },
})

describe('PreviewsOverview', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists previews of every app with the live count', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve({
              limits: { max_per_app: 3, max_total: 10, live_total: 1 },
              previews: [
                {
                  app_name: 'shop',
                  pr_number: 7,
                  preview_app_id: 'shop-pr-7',
                  branch: 'feat/cart',
                  status: 'awaiting_approval',
                },
              ],
            }),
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
    expect(
      await screen.findByRole('link', { name: 'shop PR #7' }),
    ).toHaveAttribute('href', '/apps/shop/previews')
    expect(screen.getByText('1 of 10 previews live')).toBeInTheDocument()
    expect(screen.getByText('Awaiting approval')).toBeInTheDocument()
  })
})
