import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AppImportRun } from './AppImportRun'
import migrationEn from '../locales/en/migration.json'
import type { AppImportItem, AppImportSession } from '../queries/appImport'
import { createTestQueryClient } from '@/test/testQueryClient'

const navigate = vi.fn<(arg: { search: unknown }) => void>()
let features: string[] = []
const createMutate = vi.fn()
const membersMutate = vi.fn()

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
  useNavigate: () => navigate,
}))
vi.mock('../hooks/useExperimental', () => ({
  useExperimentalFeatures: () => features,
}))
vi.mock('../queries/apps', () => ({
  useAppListOptional: () => ({
    data: [
      { name: 'web', project_id: 'p1' },
      { name: 'api', project_id: 'p1' },
    ],
  }),
}))
vi.mock('../queries/projectGroups', () => ({
  fetchProjectGroups: () => Promise.resolve([]),
  useCreateProjectGroup: () => ({ mutateAsync: createMutate }),
  useSetProjectGroupMembers: () => ({ mutateAsync: membersMutate }),
}))
vi.mock('./MigrationLiveProgress', () => ({
  MigrationLiveProgress: () => null,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['migration'],
  defaultNS: 'migration',
  resources: { en: { migration: migrationEn } },
  interpolation: { escapeValue: false },
})

function item(name: string, state: AppImportItem['state']): AppImportItem {
  return {
    source_id: name,
    name,
    target: name,
    kind: 'app',
    state,
    selected: true,
    reason: state === 'stage-failed' ? 'port clash' : undefined,
    entry: {
      source_id: name,
      name,
      kind: 'app',
      project: 'shop',
      source: 'compose',
      env: { plain: 2, secret: 1, empty: 0 },
      volumes: [
        { name: 'd', container_path: '/d', size_bytes: 1, size_known: true },
      ],
    },
  } as AppImportItem
}

const session = {
  id: 'run-1',
  connected: true,
  running: false,
  items: [
    item('web', 'staged'),
    item('api', 'staged'),
    item('old', 'stage-failed'),
  ],
} as unknown as AppImportSession

function renderRun() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <AppImportRun
          session={session}
          verifyView={false}
          onBack={vi.fn()}
          onNext={vi.fn()}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('AppImportRun summary', () => {
  beforeEach(() => {
    navigate.mockReset()
    createMutate.mockReset().mockResolvedValue({ id: 'g1' })
    membersMutate.mockReset().mockResolvedValue({})
  })

  it('shows counts and creates the group once on the canvas path', async () => {
    features = ['canvas']
    const user = userEvent.setup()
    renderRun()
    expect(screen.getByText('2 apps created')).toBeInTheDocument()
    expect(screen.getByText(/2 volumes and 6 env vars/)).toBeInTheDocument()
    expect(screen.getByText('old: port clash')).toBeInTheDocument()
    const btn = screen.getByRole('button', { name: 'Open on the map' })
    await user.click(btn)
    await waitFor(() => expect(navigate).toHaveBeenCalledTimes(1))
    await user.click(btn)
    await waitFor(() => expect(navigate).toHaveBeenCalledTimes(2))
    expect(createMutate).toHaveBeenCalledTimes(1)
    expect(createMutate).toHaveBeenCalledWith('shop')
    expect(navigate.mock.calls[0]?.[0].search).toEqual({
      view: 'canvas',
      node: 'group:g1',
    })
  })

  it('opens the project page without grouping when Canvas is off', async () => {
    features = []
    renderRun()
    await userEvent.click(
      screen.getByRole('button', { name: 'Open on the map' }),
    )
    await waitFor(() => expect(navigate).toHaveBeenCalled())
    expect(createMutate).not.toHaveBeenCalled()
    expect(navigate.mock.calls[0]?.[0].search).toEqual({})
  })
})
