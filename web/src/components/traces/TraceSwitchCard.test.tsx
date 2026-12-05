import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { TraceSwitchCard } from './TraceSwitchCard'
import commonEn from '../../locales/en/common.json'
import tracesEn from '../../locales/en/traces.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { TraceSwitch } from '../../types/traces'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['traces', 'common'],
  defaultNS: 'traces',
  resources: { en: { traces: tracesEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

const off: TraceSwitch = {
  app: 'web',
  enabled: false,
  runtime: 'node',
  runtime_source: 'detected',
  instrumentation: 'sdk',
  note: '',
  endpoint: 'https://cp.example.com/api/v1/otlp',
  vars: [
    { name: 'OTEL_EXPORTER_OTLP_ENDPOINT', state: 'will_add', value: 'x' },
    { name: 'OTEL_SERVICE_NAME', state: 'user_set' },
  ],
  blockers: [],
  warnings: [],
  needs_confirm: false,
  pending_redeploy: false,
}

function json(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })
}

function renderCard() {
  return render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <TraceSwitchCard app="web" />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('TraceSwitchCard', () => {
  const fetchMock = vi.fn()
  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('previews the variables, says an SDK is needed and turns on', async () => {
    let on = false
    fetchMock.mockImplementation(
      (_url: string, init?: RequestInit): Promise<Response> => {
        if (init?.method === 'POST') on = true
        return Promise.resolve(
          json(
            on
              ? {
                  ...off,
                  enabled: true,
                  redeploy: { state: 'started' },
                  spans: { arrived: false, since: '2026-01-01T00:00:00Z' },
                }
              : off,
          ),
        )
      },
    )
    const user = userEvent.setup()
    renderCard()
    expect(await screen.findByText('Yours, left alone')).toBeInTheDocument()
    expect(screen.getByText(/Node.js still needs/)).toBeInTheDocument()
    await user.click(screen.getByRole('switch'))
    expect(await screen.findByText('No spans yet')).toBeInTheDocument()
  })

  it('cannot be turned on while blocked', async () => {
    fetchMock.mockResolvedValue(
      json({
        ...off,
        blockers: [{ code: 'exporter_configured', message: 'taken' }],
      }),
    )
    renderCard()
    expect(
      await screen.findByText(/already configures its own exporter/),
    ).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByRole('switch')).toHaveAttribute(
        'aria-disabled',
        'true',
      )
    })
  })
})
