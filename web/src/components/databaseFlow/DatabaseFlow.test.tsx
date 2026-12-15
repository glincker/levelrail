import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DatabasesI18n } from '../../test/databasesI18n'
import { DatabaseFlow } from './DatabaseFlow'
import { commonEngineIds } from './logic'

const create = vi.hoisted(() => vi.fn())

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
  useNavigate: () => vi.fn(),
}))
vi.mock('../../queries/databaseEngines', () => ({
  useDatabaseEnginesOptional: () => ({ data: undefined }),
}))
vi.mock('../../queries/databases', () => ({
  useDatabases: () => ({ data: [{ name: 'postgres' }] }),
  useCreateDatabase: () => ({
    mutateAsync: create,
    isPending: false,
    isError: false,
    error: null,
  }),
}))
vi.mock('../../queries/databaseVersions', () => ({
  useDatabaseVersions: () => ({ data: undefined }),
}))
vi.mock('../../queries/backupTargets', () => ({
  useBackupTargetsOptional: () => ({ data: [] }),
}))
vi.mock('../../queries/systemStatus', () => ({
  useSystemStatusOptional: () => ({ data: undefined }),
}))
vi.mock('../../queries/dockerIntegration', () => ({
  useDockerDegradedPoll: () => ({ data: undefined }),
}))
vi.mock('../../hooks/useDatabaseNameFree', () => ({
  useDatabaseNameFree: () => undefined,
}))
vi.mock('../../hooks/useDemo', () => ({ useIsDemo: () => false }))
vi.mock('./usePlacementNodes', () => ({ usePlacementNodes: () => [] }))
vi.mock('./Placement', () => ({ Placement: () => null }))
vi.mock('./Advanced', () => ({ Advanced: () => null, NO_PROJECT: '__none__' }))
vi.mock('../databaseVersions/DatabaseVersionPicker', () => ({
  DatabaseVersionPicker: () => null,
}))
vi.mock('../../components/ui/toast', () => ({ toast: { add: vi.fn() } }))

describe('database create dialog', () => {
  afterEach(() => {
    cleanup()
    create.mockReset()
  })

  it('submits the preselected Postgres with its suggested name', async () => {
    create.mockResolvedValue({})
    const user = userEvent.setup()
    render(
      <DatabasesI18n>
        <Dialog open>
          <DialogContent>
            <DatabaseFlow onClose={() => undefined} />
          </DialogContent>
        </Dialog>
      </DatabasesI18n>,
    )
    expect(screen.getByRole('radio', { name: /Postgres/ })).toBeChecked()
    expect(screen.getByLabelText('Name')).toHaveValue('postgres-2')
    await user.click(screen.getByRole('button', { name: 'Create database' }))
    await waitFor(() => {
      expect(create).toHaveBeenCalledTimes(1)
    })
    expect(create.mock.calls[0]?.[0]).toMatchObject({
      name: 'postgres-2',
      engine: 'postgres',
      version: '16',
    })
  })

  it('keeps the other engines behind More', () => {
    expect(commonEngineIds(['postgres', 'redis', 'mariadb', 'valkey'])).toEqual(
      ['postgres', 'mariadb', 'redis'],
    )
  })
})
