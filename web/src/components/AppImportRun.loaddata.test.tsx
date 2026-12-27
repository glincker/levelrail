import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { AppImportRun } from './AppImportRun'
import migrationEn from '../locales/en/migration.json'
import type { AppImportItem, AppImportSession } from '../queries/appImport'
import { createTestQueryClient } from '@/test/testQueryClient'

let root = true

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    params,
  }: {
    children: React.ReactNode
    params: { name: string }
  }) => <a href={`/x/${params.name}`}>{children}</a>,
  useNavigate: () => vi.fn(),
}))
vi.mock('../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => root }),
}))
vi.mock('../hooks/useExperimental', () => ({
  useExperimentalFeatures: () => [],
}))
vi.mock('../queries/apps', () => ({
  useAppListOptional: () => ({ data: [] }),
}))
vi.mock('../queries/projectGroups', () => ({
  fetchProjectGroups: () => Promise.resolve([]),
  useCreateProjectGroup: () => ({ mutateAsync: vi.fn() }),
  useSetProjectGroupMembers: () => ({ mutateAsync: vi.fn() }),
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

function item(
  name: string,
  state: AppImportItem['state'],
  db: string,
  create: boolean,
): AppImportItem {
  return {
    source_id: name,
    name,
    target: name,
    kind: 'app',
    state,
    selected: true,
    entry: {
      source_id: name,
      name,
      kind: 'app',
      source: 'compose',
      env: { plain: 0, secret: 0, empty: 0 },
      databases: [
        { source_id: db, name: db, host: db, create, new_name: `${db}-new` },
      ],
    },
  } as AppImportItem
}

const session = {
  id: 'run-1',
  connected: true,
  running: false,
  items: [
    item('web', 'staged', 'pg', true),
    item('api', 'staged', 'pg', true),
    item('old', 'stage-failed', 'redis', true),
    item('job', 'staged', 'mysql', false),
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

describe('AppImportRun load data links', () => {
  it('links each created database once, by its new name', () => {
    root = true
    renderRun()
    const links = screen.getAllByRole('link', { name: /Load data into/ })
    expect(links).toHaveLength(1)
    expect(links[0]).toHaveAttribute('href', '/x/pg-new')
  })

  it('shows no link without root', () => {
    root = false
    renderRun()
    expect(
      screen.queryByRole('link', { name: /Load data into/ }),
    ).not.toBeInTheDocument()
  })
})
