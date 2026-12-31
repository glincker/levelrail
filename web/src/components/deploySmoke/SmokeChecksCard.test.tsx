import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import deploySafetyEn from '../../locales/en/deploySafety.json'
import type { DeploySmoke, SmokeChecks } from '../../types/deploySmoke'
import { SmokeChecksCard } from './SmokeChecksCard'

const abilities = vi.hoisted(() => ({ allowed: true }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => abilities.allowed }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['deploySafety'],
  defaultNS: 'deploySafety',
  resources: { en: { deploySafety: deploySafetyEn } },
  interpolation: { escapeValue: false },
})

const checks: SmokeChecks = {
  enabled: true,
  checks: [{ path: '/health', status: '200' }],
  on_failure: 'rollback',
  attempts: null,
  timeout: null,
  effective: { attempts: 3, timeout: '5s', interval: '10s', max_checks: 10 },
}
const failed: DeploySmoke = {
  deploy_id: 'dep_1',
  state: 'failed',
  runs: [
    {
      trigger: 'auto',
      status: 'failed',
      attempts: 3,
      message: '1 of 1 smoke checks failed',
      finished_at: '2026-12-24T10:00:00Z',
      results: [
        {
          path: '/health',
          expected: '200',
          outcome: 'failed',
          code: 500,
          error: 'returned 500, expected 200',
          latency_ms: 12,
        },
      ],
    },
  ],
}

function renderCard(saved: SmokeChecks, result: DeploySmoke) {
  const puts: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'PUT' && typeof init.body === 'string') {
        puts.push(JSON.parse(init.body))
      }
      const body = url.endsWith('/smoke-checks') ? saved : result
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={new QueryClient()}>
        <SmokeChecksCard appName="web" deployId="dep_1" />
      </QueryClientProvider>
    </I18nextProvider>,
  )
  return puts
}

describe('SmokeChecksCard', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    abilities.allowed = true
  })

  it('names the path that failed and why', async () => {
    renderCard(checks, failed)
    expect(await screen.findByText('/health')).toBeInTheDocument()
    expect(screen.getByText('returned 500, expected 200')).toBeInTheDocument()
  })

  it('saves the edited paths and keeps the chosen action', async () => {
    const puts = renderCard(checks, failed)
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Add a path' }))
    fireEvent.change(screen.getByLabelText('Path 2'), {
      target: { value: ' /login ' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(puts).toHaveLength(1)
    })
    expect(puts[0]).toEqual({
      enabled: true,
      checks: [
        { path: '/health', status: '200' },
        { path: '/login', status: '200-399' },
      ],
      on_failure: 'rollback',
      attempts: null,
      timeout: null,
    })
  })

  it('saves and reloads the body text of a path', async () => {
    const puts = renderCard(
      {
        ...checks,
        checks: [{ path: '/health', status: '200', contains: 'ready' }],
      },
      failed,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    const field = await screen.findByLabelText(
      'Text the body of path 1 must contain',
    )
    expect(field).toHaveValue('ready')
    fireEvent.change(field, { target: { value: 'status ok' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(puts).toHaveLength(1)
    })
    expect(puts[0]).toMatchObject({
      checks: [{ path: '/health', status: '200', contains: 'status ok' }],
    })
  })

  it('offers setup when there are no paths, but not to a viewer', async () => {
    abilities.allowed = false
    renderCard(
      { ...checks, enabled: false, checks: [] },
      { deploy_id: 'dep_1', state: 'off', runs: [] },
    )
    const setUp = await screen.findByRole('button', { name: 'Set up' })
    expect(setUp).toHaveAttribute('aria-disabled', 'true')
    fireEvent.click(setUp)
    expect(screen.queryByLabelText('Path 1')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Check now' })).toBeNull()
  })
})
