import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { RollbackWithDataDialog } from './RollbackWithDataDialog'
import deploysEn from '../locales/en/deploys.json'
import type { PredeploySnapshot } from '../types/predeploySnapshot'
import type { DeployCompare } from '../types/deployCompare'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@/components/ui/toast', () => ({
  toast: { add: vi.fn() },
}))

const instance = i18next.createInstance()

beforeAll(async () => {
  await instance.use(initReactI18next).init({
    lng: 'en',
    fallbackLng: 'en',
    ns: ['deploys'],
    defaultNS: 'deploys',
    resources: { en: { deploys: deploysEn } },
    interpolation: { escapeValue: false },
  })
})

const snap = (over: Partial<PredeploySnapshot> = {}): PredeploySnapshot => ({
  id: 's1',
  deploy_id: 'dep_1',
  prior_deploy_id: 'dep_0',
  database_name: 'orders-db',
  backup_id: 'b1',
  status: 'succeeded',
  size_bytes: 10,
  created_at: '2026-10-28T10:00:00Z',
  ...over,
})

const compare: DeployCompare = {
  service_name: 'web',
  from: {
    deploy_id: 'dep_0',
    is_current: false,
    image: 'web:1',
    port: 3000,
    env: [{ key: 'KEEP', kind: 'literal', value: '1' }],
  },
  to: { is_current: true, image: 'web:2', port: 3000 },
  changes: [{ field: 'image', from: 'web:1', to: 'web:2' }],
  env_changes: [
    { key: 'ADDED_LATER', kind: 'literal', status: 'added' },
    { key: 'FLAG', kind: 'literal', status: 'changed', from: 'a', to: 'b' },
  ],
  unsnapshotted_fields: [],
  note: '',
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function renderDialog(
  rows: PredeploySnapshot[],
  protectedEnv = false,
  compareStatus = 200,
) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        url.includes('/deploys/compare')
          ? json(compare, compareStatus)
          : json(rows),
      ),
    ),
  )
  const client = createTestQueryClient()
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={instance}>
        <RollbackWithDataDialog
          appName="web"
          deployId="dep_1"
          protectedEnv={protectedEnv}
          open
          onOpenChange={vi.fn()}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RollbackWithDataDialog', () => {
  it('lists the snapshot, warns about the swap and enables the action once the name is typed', async () => {
    renderDialog([snap()])
    expect(await screen.findByText('orders-db')).toBeInTheDocument()
    expect(screen.getByText(/restored into a new database/)).toBeInTheDocument()
    const action = screen.getByRole('button', { name: 'Roll back with data' })
    expect(action).toBeDisabled()
    fireEvent.change(await screen.findByRole('textbox'), {
      target: { value: 'web' },
    })
    expect(action).toBeEnabled()
  })

  it('disables with a reason when no snapshot exists for the deploy', async () => {
    renderDialog([snap({ deploy_id: 'other' })])
    expect(
      await screen.findByText(/No usable snapshot was taken/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Roll back with data' }),
    ).toBeDisabled()
  })

  it('disables with a reason in a protected environment', async () => {
    renderDialog([snap()], true)
    expect(await screen.findByText(/protected environment/)).toBeInTheDocument()
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Roll back with data' }),
      ).toBeDisabled(),
    )
  })

  it('shows the image and env keys the rollback would change', async () => {
    renderDialog([snap()])
    const panel = await screen.findByRole('region', { name: 'What changes' })
    expect(panel).toHaveTextContent('web:2')
    expect(panel).toHaveTextContent('web:1')
    expect(panel).toHaveTextContent('Env removed')
    expect(panel).toHaveTextContent('ADDED_LATER')
    expect(panel).toHaveTextContent('Env reverted')
    expect(panel).toHaveTextContent('FLAG')
    expect(fetch).toHaveBeenCalledWith(
      expect.stringContaining('/deploys/compare?from=dep_0'),
      { signal: expect.any(AbortSignal) as AbortSignal },
    )
  })

  it('omits the panel without claims when the comparison fails', async () => {
    renderDialog([snap()], false, 500)
    expect(await screen.findByText('orders-db')).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: 'What changes' })).toBeNull(),
    )
  })
})

describe('RollbackWithDataDialog without a target', () => {
  it('shows the empty state and no destructive warning', async () => {
    renderDialog([snap({ deploy_id: 'other' })])
    expect(
      await screen.findByText('No earlier release to roll back to'),
    ).toBeInTheDocument()
    expect(screen.queryByText(/restored into a new database/)).toBeNull()
    expect(screen.queryByRole('textbox')).toBeNull()
  })
})
