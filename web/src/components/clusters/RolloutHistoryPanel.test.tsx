import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import clustersEn from '../../locales/en/clusters.json'
import commonEn from '../../locales/en/common.json'
import { RolloutHistoryPanel } from './RolloutHistoryPanel'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))
vi.mock('@/components/ui/RoleGate', () => ({
  RoleGate: ({ children }: { children: ReactNode }) => <>{children}</>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'clusters'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, clusters: clustersEn } },
  interpolation: { escapeValue: false },
})

const history = {
  app: 'web',
  namespace: 'ns',
  revisions: [
    {
      revision: 2,
      image: 'nginx:2',
      created: '2026-11-30T10:00:00Z',
      ready_replicas: 2,
      current: true,
    },
    {
      revision: 1,
      image: 'nginx:1',
      created: '2026-11-29T10:00:00Z',
      ready_replicas: 0,
      current: false,
    },
  ],
}

function stub(undoResponse: Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        url.endsWith('/history')
          ? new Response(JSON.stringify(history), { status: 200 })
          : undoResponse,
      ),
    ),
  )
}

function wrap() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <RolloutHistoryPanel cluster="c1" app="web" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RolloutHistoryPanel', () => {
  it('lists revisions, marks the current one and offers undo only on older ones', async () => {
    stub(new Response('{}', { status: 200 }))
    wrap()
    expect(await screen.findByText('Revision 2')).toBeInTheDocument()
    expect(screen.getByText('Current')).toBeInTheDocument()
    expect(
      screen.getAllByRole('button', { name: /Undo to revision/ }),
    ).toHaveLength(1)
  })

  it('shows the locked message on 423', async () => {
    stub(new Response(JSON.stringify({ error: 'locked' }), { status: 423 }))
    wrap()
    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('button', { name: 'Undo to revision 1' }),
    )
    await user.click(await screen.findByRole('button', { name: 'Roll back' }))
    await waitFor(() => {
      expect(screen.getByText(/Emergency lock is on/)).toBeInTheDocument()
    })
  })

  it('shows the gone message on a missing revision', async () => {
    stub(
      new Response(
        JSON.stringify({ error: 'gone', code: 'k8s_revision_gone' }),
        { status: 404 },
      ),
    )
    wrap()
    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('button', { name: 'Undo to revision 1' }),
    )
    await user.click(await screen.findByRole('button', { name: 'Roll back' }))
    await waitFor(() => {
      expect(screen.getByText(/gone from the cluster/)).toBeInTheDocument()
    })
  })
})
