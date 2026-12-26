import { renderWithQuery } from '@/test/renderWithQuery'
import { fireEvent, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { VolumeLastBackup } from './VolumeLastBackup'
import '@/test/allI18n'

let coverage: {
  data?: unknown
  isError: boolean
  error?: Error
  refetch?: () => void
}

vi.mock('../queries/backupCoverage', () => ({
  useBackupCoverage: () => coverage,
}))

const row = { kind: 'volume', app_name: 'web', name: 'data' }

beforeEach(() => {
  coverage = { data: { resources: [row] }, isError: false }
})

it('says when there is no backup', () => {
  renderWithQuery(<VolumeLastBackup app="web" volume="data" />)
  expect(screen.getByText('No good backup yet')).toBeInTheDocument()
})

it('does not claim "no backup" when the read failed, and offers a retry', () => {
  const refetch = vi.fn()
  coverage = { isError: true, error: new Error('boom'), refetch }
  renderWithQuery(<VolumeLastBackup app="web" volume="data" />)
  expect(screen.getByText('Backup status unavailable')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: /retry|try again/i }))
  expect(refetch).toHaveBeenCalled()
})
