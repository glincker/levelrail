import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18n from '../../i18n'
import { PoolerFix } from './PoolerFix'

await i18n.loadNamespaces(['fixit'])

let attached: Record<string, { database: string }> = {}

vi.mock('@tanstack/react-query', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-query')>()),
  useQuery: (options: { queryKey?: string[] }) =>
    options.queryKey?.[0] === 'pooler'
      ? { data: { enabled: false } }
      : { data: { database_env: attached } },
}))
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))
vi.mock('../../queries/apps', () => ({ appDetailQueryOptions: () => ({}) }))
vi.mock('../../queries/appConnections', () => ({
  useConnectableDatabases: () => ({
    data: [
      { name: 'main', engine: 'postgres' },
      { name: 'other', engine: 'postgres' },
    ],
  }),
}))
vi.mock('../../queries/databasePooler', () => ({
  databasePoolerQuery: () => ({ queryKey: ['pooler'] }),
  useSetDatabasePooler: () => ({ isPending: false, mutate: vi.fn() }),
}))

describe('PoolerFix', () => {
  beforeEach(() => {
    attached = { DATABASE_URL: { database: 'main' } }
  })

  it('offers the pooler for the one linked Postgres database', () => {
    render(<PoolerFix appName="web" />)
    expect(screen.getByRole('button', { name: 'Turn on pooler' })).toBeTruthy()
  })

  it('offers nothing when two are linked', () => {
    attached = {
      DATABASE_URL: { database: 'main' },
      OTHER_URL: { database: 'other' },
    }
    render(<PoolerFix appName="web" />)
    expect(screen.queryByRole('button')).toBeNull()
  })
})
