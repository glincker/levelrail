import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { createInstance } from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import smartDeployEn from '@/locales/en/smartDeploy.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ScheduledDeploysList } from './ScheduledDeploysList'

const i18n = createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { smartDeploy: smartDeployEn } },
  defaultNS: 'smartDeploy',
  interpolation: { escapeValue: false },
})

describe('ScheduledDeploysList', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('warns about a freeze and confirms before canceling', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve(
            url.endsWith('/deploy-freeze')
              ? {
                  windows: [],
                  status: { frozen: true, until: '2099-01-02T00:00:00Z' },
                }
              : init?.method === 'DELETE'
                ? {}
                : [
                    {
                      id: 's2',
                      service_name: 'shop',
                      kind: 'image',
                      image: 'nginx:2',
                      run_at: '2099-01-01T00:00:00Z',
                      status: 'pending',
                      created_at: '2026-01-01T00:00:00Z',
                    },
                  ],
          ),
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <ScheduledDeploysList appName="shop" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    const deleted = () =>
      fetchMock.mock.calls.some(([, init]) => init?.method === 'DELETE')
    expect(await screen.findByText(/will be skipped/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(deleted()).toBe(false)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Cancel deploy' }),
    )
    await waitFor(() => {
      expect(deleted()).toBe(true)
    })
  })

  it('schedules a missed image deploy again', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve(
            url.endsWith('/deploy-freeze')
              ? { windows: [], status: { frozen: false } }
              : init?.method === 'POST'
                ? {}
                : [
                    {
                      id: 's1',
                      service_name: 'shop',
                      kind: 'image',
                      image: 'nginx:1',
                      run_at: '2026-01-01T00:00:00Z',
                      status: 'missed',
                      created_at: '2026-01-01T00:00:00Z',
                    },
                  ],
          ),
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <ScheduledDeploysList appName="shop" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Run again' }),
    )
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([, init]) =>
            init?.method === 'POST' &&
            (init.body as string).includes('nginx:1'),
        ),
      ).toBe(true)
    })
  })
})
