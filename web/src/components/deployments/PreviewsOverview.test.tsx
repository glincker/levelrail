import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { createInstance } from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import previewsEn from '@/locales/en/previews.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { PreviewEnvironment } from '../../types/previewEnvironment'
import { PreviewsOverview } from './PreviewsOverview'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useBlocker: () => ({ status: 'idle' }),
    Link: ({
      children,
      params,
      to,
    }: {
      children: ReactNode
      params?: { name: string }
      to?: string
    }) => (
      <a href={params ? `/apps/${params.name}/previews` : to}>{children}</a>
    ),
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
              limits: {
                max_per_app: 3,
                max_total: 10,
                live_total: 1,
                budget_memory_mib: 1024,
                used_memory_mib: 512,
              },
              previews: [
                {
                  app_name: 'shop',
                  pr_number: 7,
                  preview_app_id: 'shop-pr-7',
                  branch: 'feat/cart',
                  status: 'awaiting_approval',
                  created_at: '2026-01-01T00:00:00Z',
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
    expect(
      screen.getByText('Preview memory budget: 512 of 1024 MiB reserved'),
    ).toBeInTheDocument()
    expect(screen.getByText('Awaiting approval')).toBeInTheDocument()
    expect(screen.getByText(/^Created/)).toBeInTheDocument()
  })

  function renderOne(extra: Partial<PreviewEnvironment>, teardownStatus = 200) {
    const fetchMock = vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve({
        ok: true,
        status: init?.method === 'POST' ? teardownStatus : 200,
        json: () =>
          Promise.resolve(
            url.includes('preview-groups')
              ? []
              : {
                  limits: { max_per_app: 3, max_total: 10, live_total: 1 },
                  previews: [
                    {
                      app_name: 'shop',
                      pr_number: 7,
                      preview_app_id: 'shop-pr-7',
                      branch: 'feat/cart',
                      status: 'active',
                      ...extra,
                    },
                  ],
                },
          ),
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <PreviewsOverview />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    return fetchMock
  }

  it.each([
    ['running', 'Running'],
    ['not_running', 'Not running'],
    ['asleep', 'Asleep'],
    ['stopped', 'Stopped'],
    ['expiring', 'Expiring'],
    ['removing', 'Removing'],
    ['removal_failed', 'Removal failed'],
    ['a_newer_word', 'Active'],
  ])('shows the state %s as %s', async (state, label) => {
    renderOne({ state })
    expect(await screen.findByText(label)).toBeInTheDocument()
  })

  it('says what a failed removal left and retries it', async () => {
    const user = userEvent.setup()
    const fetchMock = renderOne(
      {
        status: 'removing',
        state: 'removal_failed',
        status_reason: 'teardown left 1 resource(s) undeleted: shop-pr-7-db',
      },
      207,
    )
    expect(await screen.findByText(/shop-pr-7-db/)).toBeInTheDocument()
    expect(screen.getByText(previewsEn.teardown.leftNext)).toBeInTheDocument()
    await user.click(
      screen.getByRole('button', {
        name: 'Try again to remove the preview for PR #7',
      }),
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/shop/previews/7/teardown',
        { method: 'POST' },
      )
    })
  })

  it('links to the captured mail only when the server sends a path', async () => {
    renderOne({ mail_url: '/apps/shop-pr-7-mail' })
    expect(
      await screen.findByRole('link', { name: 'Open mail' }),
    ).toHaveAttribute('href', '/apps/shop-pr-7-mail')
  })

  it('shows no mail link without a path', async () => {
    renderOne({ state: 'running' })
    await screen.findByText('Running')
    expect(screen.queryByText('Open mail')).not.toBeInTheDocument()
  })

  it('offers copy URL and redeploy on a running preview', async () => {
    renderOne({ status: 'active', domain: 'pr7.shop.test' })
    expect(
      await screen.findByRole('button', { name: /: https?:\/\/pr7\.shop/ }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: /redeploy.*pull request 7/i }),
    ).toBeInTheDocument()
  })

  it('redeploys a failed preview from the overview', async () => {
    const user = userEvent.setup()
    const fetchMock = renderOne({ status: 'failed' })
    await user.click(
      await screen.findByRole('button', { name: /redeploy.*pull request 7/i }),
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/shop/previews/7/redeploy',
        { method: 'POST' },
      )
    })
  })
})
