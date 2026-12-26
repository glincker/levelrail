import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import nodeResumeEn from '../../locales/en/nodeResume.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { RebootAffectedList } from './RebootAffectedList'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodeResume', 'common'],
  defaultNS: 'nodeResume',
  resources: { en: { nodeResume: nodeResumeEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

describe('RebootAffectedList', () => {
  it('names what goes down, including items that could not move', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              items: [
                { kind: 'app', name: 'web', target_node: null },
                { kind: 'database', name: 'pg', target_node: null },
              ],
              moves: 0,
              stays: 2,
            }),
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <RebootAffectedList nodeId="local" onOpenDrains={() => undefined} />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('A reboot takes these down')).toBeTruthy()
    expect(screen.getByText('web')).toBeTruthy()
    expect(screen.getByText('pg')).toBeTruthy()
  })

  it('offers a retry when the plan fails to load', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <RebootAffectedList nodeId="local" onOpenDrains={() => undefined} />
      </QueryClientProvider>,
    )
    const retry = await screen.findByRole('button', { name: 'Retry' })
    const before = fetchMock.mock.calls.length
    fireEvent.click(retry)
    await waitFor(() => {
      expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
    })
  })
})
