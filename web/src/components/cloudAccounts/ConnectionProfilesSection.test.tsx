import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { ConnectionProfile } from '../../types/connectionProfiles'
import { ConnectionProfilesSection } from './ConnectionProfilesSection'
import { oversizedFile, unreadableFile } from '../../test/badFiles'

const profiles: ConnectionProfile[] = [
  {
    id: 'p1',
    name: 'edge-1',
    host: '203.0.113.9',
    port: 22,
    labels: {},
    provider: 'hostinger',
    credentialName: 'hostinger-main',
    credentialStatus: 'missing',
    heldBy: 'this',
  },
]
const idle = {
  mutate: vi.fn(),
  reset: vi.fn(),
  isPending: false,
  isError: false,
}

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('../../hooks/useCloudAccountActions', () => ({
  useCloudAccountActions: () => ({ create: true, view: true }),
}))
vi.mock('../../queries/nodes', () => ({
  useNodeListOptional: () => ({ data: [] }),
}))
vi.mock('../../queries/connectionProfiles', () => ({
  useConnectionProfiles: () => ({
    isPending: false,
    isError: false,
    data: profiles,
  }),
  useTrustedInstances: () => ({ data: { trusted: [] } }),
  useCreateConnectionProfile: () => idle,
  useDeleteConnectionProfile: () => idle,
  useExportConnectionProfiles: () => idle,
  useImportConnectionProfiles: () => idle,
  useRemoveTrustedInstance: () => idle,
  useSealedExport: () => idle,
}))

describe('ConnectionProfilesSection', () => {
  it('asks before removing a profile', async () => {
    render(<ConnectionProfilesSection />)
    await userEvent.click(
      screen.getByRole('button', { name: 'profiles.remove' }),
    )
    expect(screen.getByText('profiles.removeConsequence')).toBeInTheDocument()
    expect(idle.mutate).not.toHaveBeenCalled()
  })

  it('keeps the bundle text when an import file cannot be read', async () => {
    render(<ConnectionProfilesSection />)
    await userEvent.click(
      screen.getByRole('button', { name: 'profiles.import' }),
    )
    const box = screen.getByLabelText('profiles.importLabel')
    await userEvent.type(box, 'bundle')
    const input = screen.getByLabelText('profiles.importFile')
    for (const [file, key] of [
      [oversizedFile('big.json'), 'fileRead.tooLarge'],
      [unreadableFile('gone.json'), 'fileRead.unreadable'],
    ] as const) {
      fireEvent.change(input, { target: { files: [file] } })
      await screen.findByText(key)
      expect(box).toHaveValue('bundle')
    }
  })

  it('shows the holder and a missing credential, and opens the import dialog', async () => {
    render(<ConnectionProfilesSection />)
    expect(screen.getByText('edge-1')).toBeInTheDocument()
    expect(screen.getByText('profiles.heldThis')).toBeInTheDocument()
    expect(screen.getByText('profiles.credentialMissing')).toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', { name: 'profiles.import' }),
    )
    expect(screen.getByLabelText('profiles.importLabel')).toBeInTheDocument()
  })
})
