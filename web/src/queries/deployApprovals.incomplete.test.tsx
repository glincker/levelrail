import { render, renderHook, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import { createTestQueryClient } from '@/test/testQueryClient'
import commonEn from '../locales/en/common.json'
import composeEn from '../locales/en/compose.json'
import { useApproveDeployApproval } from './deployApprovals'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common', 'compose'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, compose: composeEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('names the data and containers an approved delete left behind', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        Response.json({
          approval: { id: 'a1', service_name: 'web', status: 'approved' },
          volumes_kept: [
            { name: 'data', node_name: 'node-b', reason: 'node offline' },
          ],
          teardown_pending: true,
        }),
      ),
    ),
  )
  const add = vi.spyOn(toast, 'add').mockReturnValue('')
  const client = createTestQueryClient()
  const { result } = renderHook(() => useApproveDeployApproval(), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
  await result.current.mutateAsync({ id: 'a1' })
  await waitFor(() => {
    expect(add).toHaveBeenCalledTimes(1)
  })
  const shown = add.mock.lastCall?.[0]
  expect(shown).toMatchObject({ title: 'web', type: 'warning', timeout: 0 })
  render(
    <I18nextProvider i18n={testI18n}>{shown?.description}</I18nextProvider>,
  )
  expect(
    screen.getByText('App "web" deleted, cleanup pending.'),
  ).toBeInTheDocument()
  expect(screen.getByText('Kept volumes: data (node-b)')).toBeInTheDocument()
})
