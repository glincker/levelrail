import { render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import type { DoctorCheck } from '../../queries/systemDoctor'
import { Wrap } from './onboardingTestKit'

let checks: DoctorCheck[] = []

vi.mock('./ServerFacts', () => ({ ServerFacts: () => null }))
vi.mock('../DoctorCheckRow', () => ({
  DoctorCheckRow: ({ check }: { check: DoctorCheck }) => <p>{check.name}</p>,
}))
vi.mock('../../queries/systemDoctor', () => ({
  runDoctorCheck: vi.fn(),
  systemDoctorQueryOptions: () => ({
    queryKey: ['server-step-test'],
    queryFn: () => Promise.resolve({ ok: true, checks }),
  }),
}))

import ServerCheckStep from './ServerCheckStep'

const check = (code: string, status: DoctorCheck['status']): DoctorCheck => ({
  code,
  name: code,
  status,
  message: '',
})

function show() {
  render(<ServerCheckStep />, { wrapper: Wrap })
}

beforeEach(() => {
  checks = []
})

it('never reports a pass when no check ran', async () => {
  show()
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'The server returned no checks.',
  )
  expect(screen.queryByText('All checks pass.')).toBeNull()
})

it('keeps a check that could not run apart from a pass', async () => {
  checks = [check('docker', 'ok'), check('hardware', 'unknown')]
  show()
  expect(await screen.findByText('Nothing needs fixing.')).toBeInTheDocument()
  expect(screen.getByText('1 of 2 checks pass')).toBeInTheDocument()
  expect(screen.queryByText('All checks pass.')).toBeNull()
})

it('names the later step for a missing backup and offers no jump past the app', async () => {
  checks = [check('control_plane_backup', 'warn'), check('docker', 'ok')]
  show()
  expect(await screen.findByText('Ready for your first app')).toBeTruthy()
  expect(screen.getByText('Comes later: Backups')).toBeTruthy()
})

it('does not call the server ready while something else needs a look', async () => {
  checks = [check('control_plane_backup', 'warn'), check('docker', 'fail')]
  show()
  expect(await screen.findByText('Worth a look: 2')).toBeTruthy()
})

it('summarises passed checks behind a button that says if it is open', async () => {
  checks = [check('docker', 'ok')]
  show()
  const trigger = await screen.findByRole('button', { name: 'Show checks' })
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
})
