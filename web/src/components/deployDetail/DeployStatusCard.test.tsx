import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import deploySafetyEn from '../../locales/en/deploySafety.json'
import type { DeployState } from '../../lib/deployState'
import type { DeploySmoke, SmokeChecks } from '../../types/deploySmoke'
import { DeployStatusCard } from './DeployStatusCard'

const abilities = vi.hoisted(() => ({ allowed: true }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => abilities.allowed }),
}))
vi.mock('./useDeployDetailT', () => ({
  useDeployDetailT: () => ({ t: (k: string) => k, msg: () => '' }),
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

const live = {
  phase: 'live',
  tone: 'success',
  stuck: false,
  actions: [],
  isStatic: false,
} as unknown as DeployState

const none: SmokeChecks = {
  enabled: false,
  checks: [],
  on_failure: 'notify',
  attempts: null,
  timeout: null,
  effective: { attempts: 3, timeout: '5s', interval: '10s', max_checks: 10 },
}
const set: SmokeChecks = {
  ...none,
  enabled: true,
  checks: [{ path: '/health', status: '200' }],
}

function renderCard(saved: SmokeChecks, result: DeploySmoke) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(url.endsWith('/smoke-checks') ? saved : result),
        ),
      ),
    ),
  )
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={new QueryClient()}>
        <DeployStatusCard
          appName="web"
          deployId="dep_1"
          state={live}
          onOpenBuild={() => {}}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

const offer = 'Add a smoke check'

describe('DeployStatusCard smoke summary', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    abilities.allowed = true
  })

  it('shows a pass without offering setup', async () => {
    renderCard(set, { deploy_id: 'dep_1', state: 'passed', runs: [] })
    expect(await screen.findByText('Passed')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: offer })).toBeNull()
  })

  it('names the path that failed', async () => {
    renderCard(set, {
      deploy_id: 'dep_1',
      state: 'failed',
      runs: [
        {
          trigger: 'auto',
          status: 'failed',
          attempts: 1,
          message: '',
          finished_at: '2026-12-24T10:00:00Z',
          results: [
            {
              path: '/health',
              expected: '200',
              outcome: 'failed',
              error: 'returned 500',
              latency_ms: 1,
            },
          ],
        },
      ],
    })
    expect(await screen.findByText('/health')).toBeInTheDocument()
  })

  it('opens the dialog from the offer when none is set', async () => {
    renderCard(none, { deploy_id: 'dep_1', state: 'off', runs: [] })
    fireEvent.click(await screen.findByRole('button', { name: offer }))
    expect(await screen.findByLabelText('Path 1')).toBeInTheDocument()
  })

  it('hides the offer from a viewer', async () => {
    abilities.allowed = false
    renderCard(none, { deploy_id: 'dep_1', state: 'off', runs: [] })
    expect(await screen.findByText('Off')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: offer })).toBeNull()
  })
})
