import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { RollbackOfferButton } from './RollbackOfferButton'
import safetyEn from '../locales/en/deploySafety.json'
import commonEn from '../locales/en/common.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { RollbackOffer } from '../lib/rollbackOffer'

const toastAdd = vi.fn()
let offer: RollbackOffer | null = null

vi.mock('@/components/ui/toast', () => ({
  toast: {
    add: (...args: unknown[]) => {
      toastAdd(...args)
    },
  },
  toastAction: () => undefined,
}))
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('../queries/deployCompare', () => ({
  useDeployCompareQuery: () => ({ data: undefined, isPending: false }),
}))
vi.mock('../queries/rollbackData', () => ({
  useRollbackData: () => ({
    data: { verdict: 'none', databases: [] },
    isPending: false,
  }),
  useRefreshRollbackData: () => ({
    isPending: false,
    isError: false,
    mutate: vi.fn(),
  }),
}))
vi.mock('../hooks/useRollbackOffer', () => ({
  useRollbackOffer: () => offer,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'deploySafety'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, deploySafety: safetyEn } },
  interpolation: { escapeValue: false },
})

function stubFetch(body: unknown) {
  const fetchMock = vi.fn(() =>
    Promise.resolve({
      ok: true,
      status: 200,
      json: () => Promise.resolve(body),
    } as unknown as Response),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderButton(forDeployId?: string) {
  return render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <RollbackOfferButton appName="api" forDeployId={forDeployId} />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('RollbackOfferButton', () => {
  beforeEach(() => {
    offer = {
      deployId: 'd1',
      currentId: 'd2',
      label: 'abc1234',
      attempt: {
        id: 'd1',
        service_name: 'api',
        image: 'registry/api:abc1234',
        image_digest: 'sha256:aa',
        status: 'succeeded',
        started_at: '2026-12-20T10:00:00Z',
      },
    }
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    toastAdd.mockClear()
  })

  it('renders nothing without an offer or for another deploy row', () => {
    offer = null
    renderButton()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('hides on a row that is not the failing deploy', () => {
    renderButton('other')
    expect(screen.queryByRole('button')).toBeNull()
  })

  it.each(['sha256:aa', undefined])(
    'confirms and requests the exact previous attempt with digest %s',
    async (imageDigest) => {
      if (offer) offer.attempt.image_digest = imageDigest
      const fetchMock = stubFetch({ name: 'api' })
      renderButton('d2')
      await userEvent.click(
        screen.getByRole('button', { name: /Roll back to abc1234/ }),
      )
      await userEvent.click(
        await screen.findByRole('button', { name: 'Roll back' }),
      )
      // The open dialog also reads the git source; count only the rollback.
      const rollbacks = () =>
        (fetchMock.mock.calls as unknown[][]).filter((c) =>
          String(c[0]).includes('/deploys/d1/rollback'),
        )
      await waitFor(() => {
        expect(rollbacks()).toHaveLength(1)
      })
    },
  )

  it('reports the result when unmounted before the rollback settles', async () => {
    let answer: (response: Response) => void = () => {}
    const fetchMock = vi.fn(
      (url: string) =>
        new Promise<Response>((resolve) => {
          if (url.includes('/rollback')) answer = resolve
        }),
    )
    vi.stubGlobal('fetch', fetchMock)
    const view = renderButton()
    await userEvent.click(screen.getByRole('button', { name: /Roll back to/ }))
    await userEvent.click(
      await screen.findByRole('button', { name: 'Roll back' }),
    )
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([url]) => url.includes('/rollback')),
      ).toBe(true)
    })
    view.unmount()
    answer(Response.json({ name: 'api' }))
    await waitFor(() => {
      expect(toastAdd).toHaveBeenCalledWith(
        expect.objectContaining({ type: 'success' }),
      )
    })
  })

  it('shows the existing waiting message on a pending approval', async () => {
    stubFetch({ pending_approval: { id: 'ap1' } })
    renderButton()
    await userEvent.click(screen.getByRole('button', { name: /Roll back to/ }))
    await userEvent.click(
      await screen.findByRole('button', { name: 'Roll back' }),
    )
    await waitFor(() => {
      expect(toastAdd).toHaveBeenCalledWith(
        expect.objectContaining({
          title: 'Promotion is waiting for approval.',
        }),
      )
    })
  })
})
