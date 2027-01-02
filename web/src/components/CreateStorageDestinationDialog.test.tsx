import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { CreateStorageDestinationDialog } from './CreateStorageDestinationDialog'
import type { StorageProvider } from '../types/storage'

const createMutate = vi.fn()
const testMutate = vi.fn()
const checkMutate = vi.fn()

const providers: StorageProvider[] = [
  {
    id: 'aws',
    label: 'AWS S3',
    default_region: 'us-east-1',
    path_style: false,
    needs_account_id: false,
    needs_region: false,
    needs_endpoint: false,
  },
  {
    id: 'r2',
    label: 'Cloudflare R2',
    path_style: true,
    needs_account_id: true,
    needs_region: false,
    needs_endpoint: false,
  },
  {
    id: 'minio',
    label: 'MinIO',
    path_style: true,
    needs_account_id: false,
    needs_region: false,
    needs_endpoint: true,
  },
  {
    id: 'wasabi',
    label: 'Wasabi',
    default_region: 'us-east-1',
    path_style: false,
    needs_account_id: false,
    needs_region: false,
    needs_endpoint: false,
  },
]

vi.mock('../queries/storage', () => ({
  useStorageProviders: () => ({ data: providers }),
  useTestStorageDestination: () => ({ mutate: testMutate, isPending: false }),
  useCheckStorageDestination: () => ({
    mutate: checkMutate,
    reset: vi.fn(),
    isPending: false,
  }),
  useCreateStorageDestination: () => ({
    mutate: createMutate,
    reset: vi.fn(),
    isPending: false,
    isError: false,
    error: null,
  }),
}))

const savedKey = vi.hoisted(() => ({ useConnection: '' }))

vi.mock('../queries/backupTargets', () => ({
  useSavedKey: () => ({
    data: savedKey.useConnection
      ? {
          mode: 'reuse',
          candidates: [
            {
              ref: savedKey.useConnection,
              label: 'nightly',
              owner_label: 'nightly',
              warnings: [],
            },
          ],
        }
      : undefined,
    useConnection: savedKey.useConnection,
    setPicked: vi.fn(),
  }),
}))

afterEach(() => {
  savedKey.useConnection = ''
  createMutate.mockReset()
  testMutate.mockReset()
  checkMutate.mockReset()
})

function renderDialog() {
  render(
    <AllI18n>
      <CreateStorageDestinationDialog />
    </AllI18n>,
  )
}

function type(id: string, value: string) {
  const el = document.querySelector<HTMLInputElement>(`#${id}`)
  if (!el) throw new Error(`${id} missing`)
  fireEvent.change(el, { target: { value } })
}

describe('CreateStorageDestinationDialog', () => {
  it('opens with AWS S3 preselected and submits with only bucket and keys typed', async () => {
    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'Add destination' }))
    const aws = await screen.findByRole('radio', { name: /AWS S3/ })
    expect(aws.getAttribute('aria-checked')).toBe('true')
    expect(
      document.querySelector<HTMLInputElement>('#storage-name')?.value,
    ).toBe('aws')
    type('storage-bucket', 'logs')
    type('storage-access-key', 'AKIA')
    type('storage-secret-key', 'secret')
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }))
    await waitFor(() => expect(createMutate).toHaveBeenCalled())
    const sent = createMutate.mock.calls[0]?.[0] as Record<string, unknown>
    expect(sent).toMatchObject({
      name: 'aws',
      preset: 'aws',
      bucket: 'logs',
      region: 'us-east-1',
      verify: true,
    })
  })

  it('lists every provider in one picker and keeps path style under Advanced', async () => {
    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'Add destination' }))
    await screen.findByRole('radio', { name: /AWS S3/ })
    expect(
      screen.queryByRole('checkbox', { name: /virtual-hosted/ }),
    ).toBeNull()
    expect(screen.getByRole('radio', { name: /Wasabi/ })).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Advanced' }))
    expect(
      screen.getByRole('checkbox', { name: /virtual-hosted/ }),
    ).toBeTruthy()
  })

  it('tests the typed details without saving them', async () => {
    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'Add destination' }))
    await screen.findByRole('radio', { name: /AWS S3/ })
    type('storage-bucket', 'logs')
    type('storage-access-key', 'AKIA')
    type('storage-secret-key', 'secret')
    fireEvent.click(screen.getByRole('button', { name: 'Test connection' }))
    expect(checkMutate.mock.calls[0]?.[0]).toMatchObject({ bucket: 'logs' })
    expect(createMutate).not.toHaveBeenCalled()
  })

  it('switching to R2 swaps the suggested name and asks for the account id', async () => {
    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'Add destination' }))
    fireEvent.click(await screen.findByRole('radio', { name: /Cloudflare R2/ }))
    expect(
      document.querySelector<HTMLInputElement>('#storage-name')?.value,
    ).toBe('r2')
    expect(document.querySelector('#storage-account')).toBeTruthy()
  })

  it('keeps the dialog open with the server message when the first test fails', async () => {
    createMutate.mockImplementation(
      (_body, opts: { onSuccess: (d: unknown) => void }) => {
        opts.onSuccess({ id: 'd1', name: 'aws' })
      },
    )
    testMutate.mockImplementation(
      (_id, opts: { onSuccess: (r: unknown) => void }) => {
        opts.onSuccess({ ok: false, message: 'access denied', steps: [] })
      },
    )
    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'Add destination' }))
    await screen.findByRole('radio', { name: /AWS S3/ })
    type('storage-bucket', 'logs')
    type('storage-access-key', 'AKIA')
    type('storage-secret-key', 'secret')
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }))
    expect(await screen.findByText('access denied')).toBeTruthy()
    expect(testMutate).toHaveBeenCalledWith('d1', expect.anything())
  })
})
