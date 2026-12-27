import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import { DatabasesI18n } from '../test/databasesI18n'
import { CreateDatabaseFields } from './CreateDatabaseFields'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))
vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('./databaseVersions/DatabaseVersionPicker', () => ({
  DatabaseVersionPicker: ({
    id,
    value,
    onChange,
  }: {
    id: string
    value: string
    onChange: (next: string) => void
  }) => (
    <input id={id} value={value} onChange={(e) => onChange(e.target.value)} />
  ),
}))
vi.mock('../queries/databaseEngines', () => ({
  useDatabaseEnginesOptional: () => ({ data: [] }),
  useLatestDatabaseVersion: () => ({ data: undefined }),
}))
vi.mock('../queries/nodes', () => ({
  useNodeListOptional: () => ({ data: [] }),
}))
vi.mock('../queries/projects', () => ({
  useProjectListOptional: () => ({ data: [] }),
}))
vi.mock('../queries/systemStatus', () => ({
  useSystemStatusOptional: () => ({ data: undefined }),
}))
vi.mock('../queries/databases', () => ({
  useCreateDatabase: () => ({
    mutate: (_req: unknown, opts: { onSuccess: (created: object) => void }) =>
      opts.onSuccess({
        name: 'shop',
        version_resolution: { requested: 'latest', version: '17.2' },
      }),
    reset: vi.fn(),
    isPending: false,
  }),
  useDatabases: () => ({ data: [{ name: 'orders' }] }),
}))

describe('CreateDatabaseFields', () => {
  it('states which version latest resolved to', async () => {
    const user = userEvent.setup()
    render(
      <DatabasesI18n>
        <CreateDatabaseFields open engine="postgres" onCreated={() => {}} />
      </DatabasesI18n>,
    )
    await user.type(document.getElementById('database-name')!, 'shop')
    await user.type(document.getElementById('database-version')!, 'latest')
    await user.click(screen.getByRole('button', { name: /create/i }))
    await waitFor(() =>
      expect(toast.add).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'Latest (resolved: 17.2)' }),
      ),
    )
  })

  it('blocks submit on a taken name', async () => {
    const user = userEvent.setup()
    render(
      <DatabasesI18n>
        <CreateDatabaseFields open engine="postgres" onCreated={() => {}} />
      </DatabasesI18n>,
    )
    const name = document.getElementById('database-name')!
    await user.clear(name)
    await user.type(name, 'orders')
    expect(name).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByRole('button', { name: /create/i })).toBeDisabled()
  })
})
