import { render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import onboardingEn from '../../locales/en/onboarding.json'
import { Wrap } from './onboardingTestKit'

let canProtect = true
let state = 'unprotected'
vi.mock('../../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => canProtect,
}))
vi.mock('../../queries/backupCoverage', () => ({
  backupCoverageQueryOptions: () => ({
    queryKey: ['coverage'],
    queryFn: () =>
      Promise.resolve({
        resources: [{ kind: 'database', name: 'db', state }],
        targets: [],
        defaults: { schedule: '0 3 * * *', retain: 7, retain_days: 0 },
        summary: { scratch: 0 },
      }),
  }),
}))
vi.mock('../../queries/backupTargets', () => ({
  backupTargetListQueryOptions: () => ({
    queryKey: ['targets'],
    queryFn: () =>
      Promise.resolve([{ id: 't1', name: 'Offsite', provider: 'aws' }]),
  }),
  useTestBackupTarget: () => ({
    mutate: vi.fn(),
    isPending: false,
    isError: false,
    isSuccess: false,
  }),
}))

import BackupsStep from './BackupsStep'

const show = () =>
  render(
    <Wrap>
      <BackupsStep />
    </Wrap>,
  )
const protect = { name: onboardingEn.backups.protect }

beforeEach(() => {
  canProtect = true
  state = 'unprotected'
})

it('offers to protect unprotected data', async () => {
  show()
  expect(await screen.findByRole('button', protect)).toBeInTheDocument()
})

it('hides it when nothing is unprotected', async () => {
  state = 'verified'
  show()
  await screen.findByText('Offsite')
  expect(screen.queryByRole('button', protect)).not.toBeInTheDocument()
})

it('hides it without permission', async () => {
  canProtect = false
  show()
  await screen.findByText('Offsite')
  expect(screen.queryByRole('button', protect)).not.toBeInTheDocument()
})
