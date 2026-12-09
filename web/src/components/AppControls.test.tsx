import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../locales/en/common.json'
import appServicesEn from '../locales/en/appServices.json'
import envEditorEn from '../locales/en/envEditor.json'
import uiSharedEn from '../locales/en/uiShared.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AppProcessesCard } from './AppProcessesCard'
import { PreviewEnvExcludeRow } from './PreviewEnvExcludeRow'
import { EnvRevisionsSection } from './env/EnvRevisionsSection'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common', 'appServices', 'envEditor', 'uiShared'],
  defaultNS: 'common',
  resources: {
    en: {
      common: commonEn,
      appServices: appServicesEn,
      envEditor: envEditorEn,
      uiShared: uiSharedEn,
    },
  },
  interpolation: { escapeValue: false },
})

const fetchMock = vi.fn()

function respond(routes: Record<string, unknown>) {
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    const key = `${init?.method ?? 'GET'} ${url}`
    return Promise.resolve(
      new Response(JSON.stringify(routes[key] ?? {}), { status: 200 }),
    )
  })
}

function renderUi(ui: ReactNode) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>{ui}</I18nextProvider>
    </QueryClientProvider>,
  )
}

const sent = (method: string, url: string) =>
  fetchMock.mock.calls.find(
    ([u, init]) => u === url && (init as RequestInit)?.method === method,
  )?.[1] as RequestInit | undefined

describe('app controls', () => {
  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('scales a worker and retries a failed release', async () => {
    respond({
      'GET /api/v1/apps/web/processes': {
        processes: [
          { name: 'web', replicas: 1 },
          { name: 'worker', command: ['run', 'jobs'], replicas: 1 },
        ],
        release: { command: ['migrate'], status: 'failed', output: 'boom' },
      },
    })
    renderUi(<AppProcessesCard appName="web" />)
    await userEvent.click(
      await screen.findByRole('button', { name: /increase/i }),
    )
    await userEvent.click(screen.getByRole('button', { name: 'Retry release' }))
    await waitFor(() => {
      expect(sent('PUT', '/api/v1/apps/web/processes/worker')?.body).toBe(
        '{"replicas":2}',
      )
      expect(
        sent('POST', '/api/v1/apps/web/processes/release/retry'),
      ).toBeDefined()
    })
  })

  it('shows the name diff and restores after the app name is typed', async () => {
    const rev = (n: number) => ({
      rev: n,
      at: '2026-01-01T00:00:00Z',
      actor: 'sam',
      names: ['PORT'],
    })
    respond({
      'GET /api/v1/apps/web/env/revisions': { revisions: [rev(2), rev(1)] },
      'GET /api/v1/apps/web/env/revisions/diff?from=2&to=1': {
        added: ['OLD_KEY'],
        removed: ['NEW_KEY'],
        changed: [],
        changed_hidden: true,
      },
    })
    renderUi(<EnvRevisionsSection appName="web" />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Restore version 1' }),
    )
    expect(await screen.findByText('OLD_KEY')).toBeInTheDocument()
    expect(screen.getByText('NEW_KEY')).toBeInTheDocument()
    const confirm = screen.getByRole('button', { name: 'Restore' })
    expect(confirm).toBeDisabled()
    await userEvent.type(screen.getByRole('textbox'), 'web')
    await userEvent.click(confirm)
    await waitFor(() => {
      expect(
        sent('POST', '/api/v1/apps/web/env/revisions/1/restore')?.body,
      ).toBe('{"confirm":"web"}')
    })
  })

  it('lists the excluded variables, keeps one out and allows one again', async () => {
    respond({
      'GET /api/v1/apps/web/preview-env-exclude': { keys: ['API'] },
    })
    renderUi(<PreviewEnvExcludeRow appName="web" keys={['TOKEN', 'API']} />)
    const allow = await screen.findByRole('button', { name: /remove.*API/i })
    await userEvent.selectOptions(
      screen.getByLabelText('Keep out of previews'),
      'TOKEN',
    )
    await userEvent.click(screen.getByRole('button', { name: 'Keep out' }))
    await userEvent.click(allow)
    await waitFor(() => {
      expect(
        sent('PUT', '/api/v1/apps/web/preview-env-exclude/TOKEN'),
      ).toBeDefined()
      expect(
        sent('DELETE', '/api/v1/apps/web/preview-env-exclude/API'),
      ).toBeDefined()
    })
  })
})
