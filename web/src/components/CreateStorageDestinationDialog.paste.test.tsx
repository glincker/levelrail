import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { pasteInto } from '@/test/pasteInto'
import { CreateStorageDestinationDialog } from './CreateStorageDestinationDialog'

const base = {
  path_style: true,
  needs_account_id: false,
  needs_region: false,
  needs_endpoint: false,
}
vi.mock('../queries/storage', () => ({
  useStorageProviders: () => ({
    data: [
      { ...base, id: 'aws', label: 'AWS S3', default_region: 'us-east-1' },
      { ...base, id: 'r2', label: 'Cloudflare R2', needs_account_id: true },
    ],
  }),
  useTestStorageDestination: () => ({ mutate: vi.fn(), isPending: false }),
  useCheckStorageDestination: () => ({
    mutate: vi.fn(),
    reset: vi.fn(),
    isPending: false,
  }),
  useCreateStorageDestination: () => ({
    mutate: vi.fn(),
    reset: vi.fn(),
    isPending: false,
    isError: false,
    error: null,
  }),
}))
vi.mock('../queries/backupTargets', () => ({
  useSavedKey: () => ({
    data: undefined,
    useConnection: '',
    setPicked: vi.fn(),
  }),
}))

const value = (id: string) =>
  document.querySelector<HTMLInputElement>(`#storage-${id}`)?.value

function open() {
  render(
    <AllI18n>
      <CreateStorageDestinationDialog />
    </AllI18n>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Add destination' }))
}

describe('CreateStorageDestinationDialog paste', () => {
  it('fills provider and keys from a snippet and undoes', () => {
    open()
    pasteInto(
      'Paste a bucket URL or credentials',
      'AWS_SECRET_ACCESS_KEY=hunter2secret\nAWS_ACCESS_KEY_ID=AKID\nAWS_ENDPOINT_URL_S3=https://acc.r2.cloudflarestorage.com',
    )
    expect(value('account')).toBe('acc')
    expect(value('access-key')).toBe('AKID')
    expect(value('secret-key')).toBe('hunter2secret')
    expect(document.body.textContent).not.toContain('hunter2secret')
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(value('access-key')).toBe('')
    expect(value('name')).toBe('aws')
    expect(document.querySelector('#storage-account')).toBeNull()
  })

  it('changes nothing for unknown text', () => {
    open()
    pasteInto('Paste a bucket URL or credentials', 'hello')
    expect(screen.getByText(/Not recognized/)).toBeTruthy()
    expect(value('bucket')).toBe('')
    expect(value('name')).toBe('aws')
  })
})
