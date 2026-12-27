import { Suspense, type ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import environmentsEn from '../../locales/en/environments.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { PromotionHistoryCard } from './PromotionHistoryCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['environments'],
  defaultNS: 'environments',
  resources: { en: { environments: environmentsEn } },
  interpolation: { escapeValue: false },
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const envs = [
  { id: 'e1', name: 'staging', project_id: 'p1' },
  { id: 'e2', name: 'production', project_id: 'p1' },
]

const promo = {
  id: 'pr1',
  at: '2026-12-14T10:00:00Z',
  by: 'ada',
  from_env: 'e1',
  to_env: 'e2',
  apps: [
    {
      app: 'web',
      from_digest: 'sha256:aaaaaaaaaaaabbbb',
      to_digest: 'sha256:ccccccccccccdddd',
      result: 'promoted',
    },
  ],
}

function wrap(ui: ReactNode) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <Suspense fallback={null}>{ui}</Suspense>
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

function stub(undoStatus: number, calls: string[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url.includes('/undo')) {
        calls.push(init?.body as string)
        if (undoStatus === 409) {
          return Promise.resolve(json({ error: 'already undone' }, 409))
        }
        const dry = (init?.body as string).includes('dry_run')
        return Promise.resolve(
          json({
            promotion_id: 'pr1',
            dry_run: dry,
            needs_approval: false,
            restored: 1,
            pending: 0,
            apps: promo.apps,
          }),
        )
      }
      if (url.includes('/promotions'))
        return Promise.resolve(json({ items: [promo] }))
      return Promise.resolve(json(envs))
    }),
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('PromotionHistoryCard', () => {
  it('lists rows, dry runs then undoes', async () => {
    const calls: string[] = []
    stub(200, calls)
    wrap(<PromotionHistoryCard projectId="p1" envId="e2" />)
    await userEvent.click(await screen.findByRole('button', { name: 'Undo' }))
    const confirm = await screen.findByRole('button', {
      name: 'Undo promotion',
    })
    await waitFor(() => {
      expect(confirm).toBeEnabled()
    })
    await userEvent.click(confirm)
    await screen.findByRole('status')
    expect(calls[0]).toContain('dry_run')
    expect(calls[1]).toContain('confirm')
  })

  it('keeps undo and shows the reason on a partial batch', async () => {
    const partial = {
      ...promo,
      apps: [
        ...promo.apps,
        { app: 'api', result: 'blocked', reason: 'app is protected: audit' },
      ],
    }
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          json(url.includes('/promotions') ? { items: [partial] } : envs),
        ),
      ),
    )
    wrap(<PromotionHistoryCard projectId="p1" envId="e2" />)
    expect(
      await screen.findByRole('button', { name: 'Undo' }),
    ).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /2 apps/i }))
    expect(screen.getByText(/app is protected: audit/)).toBeInTheDocument()
  })

  it('shows the 409 reason', async () => {
    stub(409, [])
    wrap(<PromotionHistoryCard projectId="p1" envId="e2" />)
    await userEvent.click(await screen.findByRole('button', { name: 'Undo' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('already undone')
  })
})
