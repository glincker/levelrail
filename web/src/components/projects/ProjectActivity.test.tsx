import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ProjectActivity } from './ProjectActivity'
import en from '../../locales/en/projectMove.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    params,
  }: {
    children: React.ReactNode
    params: { name: string }
  }) => <a href={`/apps/${params.name}`}>{children}</a>,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['projectMove'],
  defaultNS: 'projectMove',
  resources: { en: { projectMove: en } },
  interpolation: { escapeValue: false },
})

function changes(body: unknown): Response {
  return {
    ok: true,
    status: 200,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

describe('ProjectActivity', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows merged rows and filters to config', async () => {
    const at = new Date().toISOString()
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          changes({
            changes: [
              url.includes('/web/')
                ? { at, kind: 'deploy', actor: 'ann', title: 'Deployed v2' }
                : { at, kind: 'config', actor: 'bob', title: 'Changed config' },
            ],
          }),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <ProjectActivity apps={['web', 'api']} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await waitFor(() => expect(screen.getByText(/Deployed v2/)).toBeTruthy())
    await userEvent.click(screen.getByRole('button', { name: 'Config' }))
    expect(screen.queryByText(/Deployed v2/)).toBeNull()
    expect(screen.getByText(/Changed config/)).toBeTruthy()
  })

  it('reads at most four apps at once', async () => {
    let inFlight = 0
    let peak = 0
    const fetchMock = vi.fn(async () => {
      peak = Math.max(peak, ++inFlight)
      await new Promise((resolve) => setTimeout(resolve, 0))
      inFlight--
      return changes({ changes: [] })
    })
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <ProjectActivity
            apps={Array.from({ length: 20 }, (_, i) => `app${i}`)}
          />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(20))
    expect(peak).toBe(4)
  })
})
