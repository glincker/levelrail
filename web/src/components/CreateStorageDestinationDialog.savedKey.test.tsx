import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { CreateStorageDestinationDialog } from './CreateStorageDestinationDialog'

const createMutate = vi.fn()

vi.mock('../queries/storage', () => ({
  useStorageProviders: () => ({
    data: [{ id: 'aws', label: 'AWS S3', default_region: 'us-east-1' }],
  }),
  useTestStorageDestination: () => ({ mutate: vi.fn(), isPending: false }),
  useCheckStorageDestination: () => ({
    mutate: vi.fn(),
    reset: vi.fn(),
    isPending: false,
  }),
  useCreateStorageDestination: () => ({
    mutate: createMutate,
    reset: vi.fn(),
    isPending: false,
    error: null,
  }),
}))

vi.mock('../queries/backupTargets', () => ({
  useSavedKey: () => ({
    data: {
      mode: 'reuse',
      candidates: [
        { ref: 'backup:bt_1', label: 'nightly', owner_label: '', warnings: [] },
      ],
    },
    useConnection: 'backup:bt_1',
    setPicked: vi.fn(),
  }),
}))

describe('CreateStorageDestinationDialog with a saved key', () => {
  it('submits the connection and asks for no keys', () => {
    render(
      <AllI18n>
        <CreateStorageDestinationDialog />
      </AllI18n>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Add destination' }))
    expect(document.querySelector('#storage-access-key')).toBeNull()
    const bucket = document.querySelector('#storage-bucket')
    if (!bucket) throw new Error('bucket missing')
    fireEvent.change(bucket, { target: { value: 'logs' } })
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }))
    expect(createMutate.mock.calls[0]?.[0]).toMatchObject({
      use_connection: 'backup:bt_1',
    })
    expect(createMutate.mock.calls[0]?.[0]).not.toHaveProperty(
      'secret_access_key',
    )
  })
})
