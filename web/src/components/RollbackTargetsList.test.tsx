import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import commonEn from '../locales/en/common.json'
import deploySafetyEn from '../locales/en/deploySafety.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { RollbackTargetsList } from './RollbackTargetsList'

vi.mock('../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))
const copyText = vi.hoisted(() => vi.fn(() => Promise.resolve()))
vi.mock('@/lib/clipboard', () => ({ copyText }))
vi.mock('./RollbackImpactPanel', () => ({ RollbackImpactPanel: () => null }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['deploySafety', 'common'],
  defaultNS: 'deploySafety',
  resources: { en: { deploySafety: deploySafetyEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

const target = (id: string, extra: object) => ({
  deploy_id: id,
  image: `web:${id}`,
  pin_ref: `pin/${id}`,
  pinned_at: '2026-01-01T00:00:00Z',
  live: false,
  ...extra,
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RollbackTargetsList', () => {
  it('rolls back to a pinned release, not the live or gone ones', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        Response.json(
          init?.method === 'POST'
            ? {}
            : {
                targets: [
                  target('d3', { live: true }),
                  target('d2', { commit_sha: 'abcdef1234' }),
                  target('d1', { state: 'gone' }),
                ],
              },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <RollbackTargetsList appName="web" />
        </I18nextProvider>
      </QueryClientProvider>,
    )

    const button = await screen.findByRole('button', {
      name: 'Roll back to abcdef12',
    })
    expect(
      screen.getAllByRole('button', { name: /Roll back to/ }),
    ).toHaveLength(1)
    await userEvent.click(
      screen.getByRole('button', { name: 'Copy image web:d2' }),
    )
    expect(copyText).toHaveBeenCalledWith('web:d2', expect.any(Function))
    await userEvent.click(button)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Roll back' }),
    )

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/apps/web/deploys/d2/rollback',
      expect.objectContaining({ method: 'POST' }),
    )
  })
})
