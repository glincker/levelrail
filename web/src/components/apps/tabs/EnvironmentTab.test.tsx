import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import '../../../i18n'
import { EnvironmentTab } from './EnvironmentTab'

vi.mock('../../../queries/apps', () => ({
  useApp: () => ({
    data: { name: 'web', env_dirty: true, preview_env_overrides: { A: '1' } },
  }),
}))
vi.mock('../../../queries/appBranchEnv', () => ({
  useAppBranchEnvOverrides: () => ({ data: [{}, {}] }),
}))
vi.mock('../../env/EnvironmentEditor', () => ({
  EnvironmentEditor: () => null,
}))
vi.mock('../../env/RequireRefNotice', () => ({
  RequireRefNotice: () => null,
}))
vi.mock('../../env/SecretLeaksSection', () => ({
  SecretLeaksSection: () => null,
}))
vi.mock('../../env/SecretRotationSection', () => ({
  SecretRotationSection: () => null,
}))
vi.mock('../../env/EnvHealthCard', () => ({ EnvHealthCard: () => null }))
vi.mock('../../env/AppRefPicker', () => ({ AppRefPicker: () => null }))
vi.mock('../../env/RequestSecretDialog', () => ({
  RequestSecretDialog: () => null,
}))
vi.mock('../../env/CodeEnvCard', () => ({ CodeEnvCard: () => null }))
vi.mock('../PendingChangesNotice', () => ({
  PendingChangesNotice: () => null,
}))
vi.mock('../../env/RunLocallyCard', () => ({ RunLocallyCard: () => null }))
vi.mock('../../EnvActivityPanel', () => ({ EnvActivityPanel: () => null }))
vi.mock('../../AppFilesCard', () => ({ AppFilesCard: () => null }))
vi.mock('../../env/EnvContractCard', () => ({ EnvContractCard: () => null }))
vi.mock('../../addresses/ConnectionsCard', () => ({ default: () => null }))

describe('EnvironmentTab advanced', () => {
  it('counts the overrides beside a button', async () => {
    render(<EnvironmentTab name="web" />)
    expect(
      await screen.findByText('Preview overrides: 1. Branch overrides: 2.'),
    ).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Show overrides' })).toBeTruthy()
  })
})
