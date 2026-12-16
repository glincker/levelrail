import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import deploySafetyEn from '../../locales/en/deploySafety.json'
import { DeployAISummaryPanel } from './DeployAISummaryPanel'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['deploySafety'],
  defaultNS: 'deploySafety',
  resources: { en: { deploySafety: deploySafetyEn } },
  interpolation: { escapeValue: false },
})

function json(body: unknown, status = 200): Response {
  return {
    ok: status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function renderPanel() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={testI18n}>
        <DeployAISummaryPanel deployId="d1" failed />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

const base = {
  deploy_id: 'd1',
  enabled: true,
  configured: true,
  failed: true,
}

afterEach(() => vi.unstubAllGlobals())

describe('DeployAISummaryPanel', () => {
  it('renders nothing while the feature is off', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        json({ ...base, enabled: false, state: 'disabled', summary: null }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const { container } = renderPanel()
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })

  it('summarizes on request and shows the cause and next step', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? json({
              ...base,
              state: 'ready',
              summary: {
                deploy_id: 'd1',
                app_name: 'web',
                status: 'ready',
                cause: 'The app listens on 8080, not 3000.',
                next_step: 'Set the port to 8080.',
                provider: 'anthropic',
                model: 'm1',
                created_at: '2026-12-15T00:00:00Z',
              },
            })
          : json({ ...base, state: 'none', summary: null }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderPanel()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Summarize with AI' }),
    )
    expect(
      await screen.findByText('The app listens on 8080, not 3000.'),
    ).toBeInTheDocument()
    expect(screen.getByText('Set the port to 8080.')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Summarize again' }),
    ).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/deploys/d1/ai-summary',
      expect.objectContaining({ method: 'POST' }),
    )
  })
})
