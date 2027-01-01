import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import '../../i18n'
import { RestoreProofCard } from './RestoreProofCard'

vi.mock('../CreateBackupTargetDialog', () => ({
  CreateBackupTargetDialog: () => <button type="button">Connect bucket</button>,
}))
const refetch = vi.fn()
let proof: Record<string, unknown> = {}
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, ...props }: { to: string }) => <a href={to} {...props} />,
}))
vi.mock('../ApiErrorAlert', () => ({ ApiErrorAlert: () => null }))
vi.mock('../../queries/restoreProof', () => ({
  useRestoreProof: () => proof,
  useRunAppDrill: () => ({ mutate: vi.fn(), isPending: false }),
}))

describe('RestoreProofCard', () => {
  it('offers to add a remote target instead of a CLI command', async () => {
    proof = { data: { state: 'none', local_only: true, resources: [] } }
    render(<RestoreProofCard appName="web" />)
    expect(
      await screen.findByRole('button', { name: 'Connect bucket' }),
    ).toBeInTheDocument()
    expect(screen.queryByText(/levelrail-cli/)).not.toBeInTheDocument()
  })

  it('shows a load failure with a retry', async () => {
    proof = { isError: true, error: new Error('boom'), refetch }
    render(<RestoreProofCard appName="web" />)
    const retry = await screen.findByRole('button', { name: 'Retry' })
    retry.click()
    expect(refetch).toHaveBeenCalled()
  })

  it('says why a drill cannot run and links to backups', async () => {
    proof = { data: { state: 'never', proven: 0, total: 0, resources: [] } }
    render(<RestoreProofCard appName="web" />)
    expect(
      await screen.findByRole('button', { name: 'Run drill' }),
    ).toBeDisabled()
    expect(screen.getByText(/needs at least one backup/)).toBeInTheDocument()
    expect(screen.getByText('Open backups').closest('a')).toHaveAttribute(
      'href',
      '/backups',
    )
  })

  it('shows a measured restore time and says when there is none', async () => {
    proof = {
      data: {
        state: 'never',
        proven: 1,
        total: 2,
        resources: [
          {
            kind: 'database',
            name: 'db',
            state: 'proven',
            recovery_ms: 420,
            recovery_at: '2026-12-01T00:00:00Z',
            data_window_seconds: 3600,
          },
          { kind: 'volume', name: 'data', state: 'never' },
        ],
      },
    }
    render(<RestoreProofCard appName="web" />)
    expect(await screen.findByText(/Restored in 420 ms/)).toBeInTheDocument()
    expect(screen.getByText('Restore time: not measured')).toBeInTheDocument()
    expect(
      screen.getByText(/App restore time: not measured/),
    ).toBeInTheDocument()
  })
})
