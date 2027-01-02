import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { FixSafeProblems } from './FixSafeProblems'
import type { Problem } from '../../lib/dashboardProblems'
import type { ActionSpec } from '../../lib/fleetSuggestions'
import dashboardEn from '../../locales/en/dashboard.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const runs = vi.hoisted(() => ({
  runRowAction: vi.fn(() =>
    Promise.resolve({ state: 'failed', error: 'disk full' }),
  ),
  runTaskAction: vi.fn(() => Promise.resolve({ state: 'done' })),
}))
vi.mock('../../lib/rowRuns', () => runs)

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dashboard'],
  defaultNS: 'dashboard',
  resources: { en: { dashboard: dashboardEn } },
  interpolation: { escapeValue: false },
})

const problem = (name: string, spec: ActionSpec): Problem => ({
  id: name,
  ids: [name],
  tone: 'warning',
  resource: 'database',
  name,
  headline: { key: 'backup', name, count: 1, port: '' },
  why: 'backup',
  action: { key: 'backupNow', spec },
  raw: '',
})

describe('FixSafeProblems', () => {
  it('lists changes first, then runs only safe actions with a result per row', async () => {
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <FixSafeProblems
            problems={[
              problem('Backup of orders is overdue', {
                kind: 'backup-now',
                database: 'orders',
              }),
              problem('jobs', { kind: 'run-task', app: 'jobs', taskId: 't1' }),
              problem('web', { kind: 'restart', app: 'web' }),
            ]}
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Fix all safe (2)' }))
    expect(screen.getByText('Back up orders now')).toBeTruthy()
    expect(screen.queryByText(/web/)).toBeNull()
    expect(runs.runRowAction).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: 'Run 2 actions' }))
    await waitFor(() => {
      expect(screen.getByText('Done')).toBeTruthy()
    })
    expect(screen.getByText('disk full')).toBeTruthy()
    expect(runs.runRowAction).toHaveBeenCalledTimes(1)
  })
})
